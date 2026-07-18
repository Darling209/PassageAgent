package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	eino_openai "github.com/cloudwego/eino-ext/components/model/openai"

	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
)

// ArticleAgentService 文章智能体编排服务
type ArticleAgentService struct {
	chatModel        model.ToolCallingChatModel
	imageStrategy    *ImageServiceStrategy
	agentLogService  *AgentLogService
	sseManager       *common.SSEManager
	webSearchService *WebSearchService
}

// NewArticleAgentService 创建文章智能体服务
// 使用 eino OpenAI 客户端连接 DashScope（OpenAI 兼容）
func NewArticleAgentService(cfg *config.Config, imageStrategy *ImageServiceStrategy, agentLogService *AgentLogService, sseManager *common.SSEManager, webSearchService *WebSearchService) (*ArticleAgentService, error) {
	baseURL := "https://dashscope.aliyuncs.com/compatible-mode/v1"

	log.Printf("初始化 eino ChatModel (DashScope): BaseURL=%s, Model=%s, APIKey=%s...",
		baseURL, cfg.AI.DashScope.Model, maskAPIKey(cfg.AI.DashScope.APIKey))

	chatModel, err := eino_openai.NewChatModel(context.Background(), &eino_openai.ChatModelConfig{
		BaseURL: baseURL,
		Model:   cfg.AI.DashScope.Model,
		APIKey:  cfg.AI.DashScope.APIKey,
	})
	if err != nil {
		log.Printf("创建 eino ChatModel 失败: %v", err)
		return nil, fmt.Errorf("create eino chat model: %w", err)
	}

	log.Printf("eino ChatModel 初始化成功")

	return &ArticleAgentService{
		chatModel:        chatModel,
		imageStrategy:    imageStrategy,
		agentLogService:  agentLogService,
		sseManager:       sseManager,
		webSearchService: webSearchService,
	}, nil
}

// GetChatModel 获取 eino ChatModel 实例（用于共享给 Orchestrator）
func (s *ArticleAgentService) GetChatModel() model.ToolCallingChatModel {
	return s.chatModel
}

// GetLLM 获取 LLM 实例（兼容旧接口，返回 nil）
// 新代码应使用 GetChatModel()
func (s *ArticleAgentService) GetLLM() interface{} {
	return s.chatModel
}

// maskAPIKey 遮蔽 API Key 用于日志
func maskAPIKey(key string) string {
	if len(key) <= 10 {
		return "***"
	}
	return key[:10] + "***"
}

// Execute 执行完整的文章生成流程（保留用于旧版本兼容）
func (s *ArticleAgentService) Execute(ctx context.Context, state *aimodel.ArticleState) error {
	// 智能体1：生成标题
	log.Printf("智能体1：开始生成标题, taskId=%s", state.TaskID)
	if err := s.agent1GenerateTitle(ctx, state); err != nil {
		return fmt.Errorf("agent1 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":  common.SSEMsgAgent1Complete,
		"title": state.Title,
	})

	// 智能体2：生成大纲（流式）
	log.Printf("智能体2：开始生成大纲, taskId=%s", state.TaskID)
	if err := s.agent2GenerateOutlineStream(ctx, state); err != nil {
		return fmt.Errorf("agent2 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":    common.SSEMsgAgent2Complete,
		"outline": state.Outline.Sections,
	})

	// 联网搜索参考素材
	s.executeWebSearch(ctx, state)

	// 智能体3：生成正文（流式）
	log.Printf("智能体3：开始生成正文, taskId=%s", state.TaskID)
	if err := s.agent3GenerateContent(ctx, state); err != nil {
		return fmt.Errorf("agent3 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type": common.SSEMsgAgent3Complete,
	})

	// 智能体4：分析配图需求
	log.Printf("智能体4：开始分析配图需求, taskId=%s", state.TaskID)
	if err := s.agent4AnalyzeImageRequirements(ctx, state); err != nil {
		return fmt.Errorf("agent4 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":              common.SSEMsgAgent4Complete,
		"imageRequirements": state.ImageRequirements,
	})

	// 智能体5：生成配图
	log.Printf("智能体5：开始生成配图, taskId=%s", state.TaskID)
	if err := s.agent5GenerateImages(ctx, state); err != nil {
		return fmt.Errorf("agent5 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":   common.SSEMsgAgent5Complete,
		"images": state.Images,
	})

	// 图文合成：将配图插入正文
	log.Printf("开始图文合成, taskId=%s", state.TaskID)
	s.mergeImagesIntoContent(state)
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":        common.SSEMsgMergeComplete,
		"fullContent": state.FullContent,
	})

	log.Printf("文章生成完成, taskId=%s", state.TaskID)
	return nil
}

// agent1GenerateTitle 智能体1：生成标题（使用 eino）
func (s *ArticleAgentService) agent1GenerateTitle(ctx context.Context, state *aimodel.ArticleState) error {
	prompt := strings.ReplaceAll(common.Agent1TitlePrompt, "{topic}", state.Topic)
	prompt = strings.ReplaceAll(prompt, "{referenceMaterialsSection}", common.BuildTextOnlyReferenceSection(state.ReferenceMaterials))

	log.Printf("智能体1：发送请求到 LLM, promptLength=%d", len(prompt))

	msg, err := s.chatModel.Generate(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		log.Printf("智能体1：LLM 调用失败, error=%v", err)
		return fmt.Errorf("LLM call failed: %w", err)
	}

	// 采集 Token 用量
	if msg != nil && msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
		state.AddTokenUsage(msg.ResponseMeta.Usage.PromptTokens,
			msg.ResponseMeta.Usage.CompletionTokens,
			msg.ResponseMeta.Usage.TotalTokens)
	}

	content := msg.Content
	log.Printf("智能体1：收到响应, contentLength=%d, content preview=%s...",
		len(content), truncateString(content, 100))

	var title aimodel.TitleResult
	if err := json.Unmarshal([]byte(content), &title); err != nil {
		log.Printf("智能体1：标题解析失败, content=%s", content)
		return fmt.Errorf("parse title failed: %w", err)
	}

	state.Title = &title
	log.Printf("智能体1：标题生成成功, mainTitle=%s", title.MainTitle)
	return nil
}

// truncateString 截断字符串用于日志
func truncateString(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// executeWebSearch 执行联网搜索（搜索失败不中断流程）
func (s *ArticleAgentService) executeWebSearch(ctx context.Context, state *aimodel.ArticleState) {
	if s.webSearchService == nil || !s.webSearchService.IsAvailable() {
		log.Printf("联网搜索服务未配置，跳过")
		return
	}

	log.Printf("开始联网搜索参考素材, taskId=%s", state.TaskID)

	s.sseManager.Send(state.TaskID, map[string]interface{}{
		"type":    common.SSEMsgSearchStreaming,
		"message": "正在搜索相关话题...",
	})

	var queries []string
	if state.Topic != "" {
		queries = append(queries, state.Topic+" 最新案例 数据")
	}
	if state.Outline != nil {
		count := 0
		for _, section := range state.Outline.Sections {
			if count >= 2 {
				break
			}
			if section.Title != "" {
				queries = append(queries, section.Title+" 案例 趋势")
				count++
			}
		}
	}

	if len(queries) == 0 {
		return
	}

	results, err := s.webSearchService.SearchMultiple(ctx, queries)
	if err != nil {
		log.Printf("联网搜索失败（不中断流程）: %v", err)
		return
	}

	state.SearchResults = results

	s.sseManager.Send(state.TaskID, map[string]interface{}{
		"type":         common.SSEMsgSearchComplete,
		"resultsCount": len(results),
	})

	log.Printf("联网搜索完成, results=%d", len(results))
}

// agent3GenerateContent 智能体3：生成正文（流式，使用 eino Stream）
func (s *ArticleAgentService) agent3GenerateContent(ctx context.Context, state *aimodel.ArticleState) error {
	startTime := time.Now()
	agentLog := &aimodel.AgentLog{
		TaskID:    state.TaskID,
		AgentName: "agent3_generate_content",
		StartTime: startTime,
		Status:    "RUNNING",
	}

	defer func() {
		endTime := time.Now()
		agentLog.EndTime = &endTime
		duration := int(time.Since(startTime).Milliseconds())
		agentLog.DurationMs = &duration
		s.agentLogService.SaveLogAsync(agentLog)
	}()

	outlineJSON, _ := json.Marshal(state.Outline.Sections)
	prompt := strings.ReplaceAll(common.Agent3ContentPrompt, "{mainTitle}", state.Title.MainTitle)
	prompt = strings.ReplaceAll(prompt, "{subTitle}", state.Title.SubTitle)
	prompt = strings.ReplaceAll(prompt, "{outline}", string(outlineJSON))
	prompt = strings.ReplaceAll(prompt, "{searchResultsSection}", s.buildSearchResultsSection(state.SearchResults))
	prompt = strings.ReplaceAll(prompt, "{referenceMaterialsFullSection}", common.BuildFullReferenceSection(state.ReferenceMaterials))
	prompt = strings.ReplaceAll(prompt, "{memoryContext}", state.MemoryInjection) // [NEW]
	agentLog.Prompt = &prompt

	// 使用 eino Stream API 进行流式生成
	streamReader, err := s.chatModel.Stream(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("stream LLM call failed: %w", err)
	}

	var contentBuilder strings.Builder
	var lastChunk *schema.Message
	for {
		chunk, err := streamReader.Recv()
		if err != nil {
			// io.EOF indicates end of stream
			break
		}
		text := chunk.Content
		contentBuilder.WriteString(text)
		lastChunk = chunk

		s.sendMessage(state.TaskID, map[string]interface{}{
			"type":    common.SSEMsgAgent3Streaming,
			"content": text,
		})
	}

		// 采集 Token 用量（流式最后一个 chunk 通常包含 usage）
	if lastChunk != nil && lastChunk.ResponseMeta != nil && lastChunk.ResponseMeta.Usage != nil {
		state.AddTokenUsage(lastChunk.ResponseMeta.Usage.PromptTokens,
			lastChunk.ResponseMeta.Usage.CompletionTokens,
			lastChunk.ResponseMeta.Usage.TotalTokens)
	}

	state.Content = contentBuilder.String()
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"contentLength": len(state.Content),
		"message":       fmt.Sprintf("正文长度: %d 字符", len(state.Content)),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	log.Printf("智能体3：正文生成成功, length=%d", len(state.Content))
	return nil
}

// agent4AnalyzeImageRequirements 智能体4：分析配图需求（使用 eino）
func (s *ArticleAgentService) agent4AnalyzeImageRequirements(ctx context.Context, state *aimodel.ArticleState) error {
	startTime := time.Now()
	agentLog := &aimodel.AgentLog{
		TaskID:    state.TaskID,
		AgentName: "agent4_analyze_image_requirements",
		StartTime: startTime,
		Status:    "RUNNING",
	}

	defer func() {
		endTime := time.Now()
		agentLog.EndTime = &endTime
		duration := int(time.Since(startTime).Milliseconds())
		agentLog.DurationMs = &duration
		s.agentLogService.SaveLogAsync(agentLog)
	}()

	availableMethods := s.buildAvailableMethodsDescription(state.EnabledImageMethods)
	methodUsageGuide := s.buildMethodUsageGuide(state.EnabledImageMethods)

	// 系统消息：包含角色、配图方式、规则、JSON 格式等元指令
	systemPrompt := strings.ReplaceAll(common.Agent4ImageRequirementsSystemPrompt,
		"{availableMethods}", availableMethods)
	systemPrompt = strings.ReplaceAll(systemPrompt, "{methodUsageGuide}", methodUsageGuide)

	// 用户消息：仅包含待分析的文章内容
	userPrompt := strings.ReplaceAll(common.Agent4ImageRequirementsUserPrompt, "{mainTitle}", state.Title.MainTitle)
	userPrompt = strings.ReplaceAll(userPrompt, "{content}", state.Content)

	// 记录完整提示词用于日志
	fullPrompt := systemPrompt + "\n\n" + userPrompt
	agentLog.Prompt = &fullPrompt

	msg, err := s.chatModel.Generate(ctx, []*schema.Message{
		schema.SystemMessage(systemPrompt),
		schema.UserMessage(userPrompt),
	})
	if err != nil {
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		return err
	}

	// 采集 Token 用量
	if msg != nil && msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
		state.AddTokenUsage(msg.ResponseMeta.Usage.PromptTokens,
			msg.ResponseMeta.Usage.CompletionTokens,
			msg.ResponseMeta.Usage.TotalTokens)
	}

	content := msg.Content

	// 解析包含占位符的结果
	var result struct {
		ContentWithPlaceholders string                       `json:"contentWithPlaceholders"`
		ImageRequirements       []aimodel.ImageRequirement `json:"imageRequirements"`
	}
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		log.Printf("智能体4：配图需求解析失败, content=%s", content)
		agentLog.Status = "FAILED"
		errMsg := "parse image requirements failed: " + err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("parse image requirements failed: %w", err)
	}

	state.ContentWithPlaceholders = result.ContentWithPlaceholders
	validatedRequirements := s.validateAndFilterImageRequirements(result.ImageRequirements, state.EnabledImageMethods)
	state.ImageRequirements = validatedRequirements

	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"requirementsCount": len(validatedRequirements),
		"message":           fmt.Sprintf("分析出 %d 个配图需求", len(validatedRequirements)),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr

	log.Printf("智能体4：配图需求分析成功, count=%d, validated=%d",
		len(result.ImageRequirements), len(validatedRequirements))

	return nil
}

// sendMessage 发送 SSE 消息
func (s *ArticleAgentService) sendMessage(taskID string, data interface{}) {
	s.sseManager.Send(taskID, data)
}

// agent5GenerateImages 智能体5：生成配图（使用策略模式）
func (s *ArticleAgentService) agent5GenerateImages(ctx context.Context, state *aimodel.ArticleState) error {
	startTime := time.Now()
	agentLog := &aimodel.AgentLog{
		TaskID:    state.TaskID,
		AgentName: "agent5_generate_images",
		StartTime: startTime,
		Status:    "RUNNING",
	}

	defer func() {
		endTime := time.Now()
		agentLog.EndTime = &endTime
		duration := int(time.Since(startTime).Milliseconds())
		agentLog.DurationMs = &duration
		s.agentLogService.SaveLogAsync(agentLog)
	}()

	inputDataJSON, _ := json.Marshal(map[string]interface{}{
		"requirementsCount": len(state.ImageRequirements),
	})
	inputDataStr := string(inputDataJSON)
	agentLog.InputData = &inputDataStr

	var imageResults []aimodel.ImageResult

	for _, req := range state.ImageRequirements {
		imageSource := req.ImageSource
		log.Printf("智能体5：开始获取配图, position=%d, imageSource=%s, keywords=%s",
			req.Position, imageSource, req.Keywords)

		imageRequest := &aimodel.ImageRequest{
			Keywords: req.Keywords,
			Prompt:   req.Prompt,
			Position: req.Position,
			Type:     req.Type,
		}

		result, err := s.imageStrategy.GetImageAndUpload(imageSource, imageRequest)
		if err != nil {
			log.Printf("智能体5：获取图片失败, position=%d, error=%v", req.Position, err)
			continue
		}

		cosURL := result.URL
		method := result.Method

		imageResult := s.buildImageResult(&req, cosURL, method)
		imageResults = append(imageResults, imageResult)

		s.sendMessage(state.TaskID, map[string]interface{}{
			"type":  common.SSEMsgImageComplete,
			"image": imageResult,
		})

		log.Printf("智能体5：配图获取并上传成功, position=%d, method=%s", req.Position, method)
	}

	state.Images = imageResults
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"imagesCount": len(imageResults),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	return nil
}

// buildImageResult 构建配图结果对象
func (s *ArticleAgentService) buildImageResult(req *aimodel.ImageRequirement, cosURL, method string) aimodel.ImageResult {
	return aimodel.ImageResult{
		Position:      req.Position,
		URL:           cosURL,
		Method:        method,
		Keywords:      req.Keywords,
		SectionTitle:  req.SectionTitle,
		Description:   req.Type,
		PlaceholderID: req.PlaceholderID,
	}
}

// buildAvailableMethodsDescription 构建可用配图方式说明
func (s *ArticleAgentService) buildAvailableMethodsDescription(enabledMethods []string) string {
	methods := enabledMethods
	if len(methods) == 0 {
		methods = common.GetAllMethods()
		filteredMethods := []string{}
		for _, m := range methods {
			if !common.IsFallback(m) {
				filteredMethods = append(filteredMethods, m)
			}
		}
		methods = filteredMethods
	}

	var descriptions []string
	for _, method := range methods {
		desc := common.GetDescription(method)
		descriptions = append(descriptions, fmt.Sprintf("- %s: %s", method, desc))
	}

	return strings.Join(descriptions, "\n")
}

// buildMethodUsageGuide 构建各配图方式的详细使用指南
func (s *ArticleAgentService) buildMethodUsageGuide(enabledMethods []string) string {
	methods := enabledMethods
	if len(methods) == 0 {
		methods = common.GetAllMethods()
	}

	guide := strings.Builder{}

	for _, method := range methods {
		if common.IsFallback(method) {
			continue
		}

		switch method {
		case common.ImageMethodPexels:
			guide.WriteString("- PEXELS: 适合真实场景、产品照片、人物照片、自然风景等写实图片\n")
			guide.WriteString("  使用方式：提供英文搜索关键词(keywords)，要准确、具体\n\n")
		case common.ImageMethodNanoBanana:
			guide.WriteString("- NANO_BANANA: 适合创意插画、信息图表、抽象概念、艺术风格等 AI 生成图片\n")
			guide.WriteString("  使用方式：提供详细的英文生图提示词(prompt)，描述场景、风格、细节\n\n")
		case common.ImageMethodMermaid:
			guide.WriteString("- MERMAID: 适合流程图、架构图、时序图、关系图、甘特图等结构化图表\n")
			guide.WriteString("  使用方式：在 prompt 字段生成完整的 Mermaid 代码，keywords 留空\n\n")
		case common.ImageMethodIconify:
			guide.WriteString("- ICONIFY: 适合图标、符号、小型装饰性图标（如：箭头、勾选、星星、心形等）\n")
			guide.WriteString("  使用方式：提供英文图标关键词（keywords），如：check、arrow、star、heart，prompt 留空\n\n")
		case common.ImageMethodEmojiPack:
			guide.WriteString("- EMOJI_PACK: 适合表情包、搞笑图片、轻松幽默的配图\n")
			guide.WriteString("  使用方式：提供中文或英文关键词（keywords），描述表情内容，如：开心、哭笑、无语、疑问，prompt 留空\n")
			guide.WriteString("  注意：系统会自动在关键词后添加\"表情包\"进行搜索\n\n")
		case common.ImageMethodSVGDiagram:
			guide.WriteString("- SVG_DIAGRAM: 适合概念示意图、思维导图样式、逻辑关系展示（不涉及精确数据）\n")
			guide.WriteString("  使用方式：在 prompt 字段描述示意图需求（中文），说明要表达的概念和关系，keywords 留空\n")
			guide.WriteString("  示例：绘制思维导图样式的图，中心是\"自律\"，周围4个分支：习惯、环境、反馈、系统\n\n")
		}
	}

	return guide.String()
}

// validateAndFilterImageRequirements 验证并过滤配图需求
func (s *ArticleAgentService) validateAndFilterImageRequirements(requirements []aimodel.ImageRequirement, enabledMethods []string) []aimodel.ImageRequirement {
	if len(enabledMethods) == 0 {
		return requirements
	}

	allowedSet := make(map[string]bool)
	for _, method := range enabledMethods {
		allowedSet[method] = true
	}

	var validated []aimodel.ImageRequirement
	for _, req := range requirements {
		imageSource := req.ImageSource

		if allowedSet[imageSource] {
			validated = append(validated, req)
		} else {
			log.Printf("配图需求不符合限制被过滤, position=%d, imageSource=%s, enabledMethods=%v",
				req.Position, imageSource, enabledMethods)

			if len(enabledMethods) > 0 {
				fallbackSource := enabledMethods[0]
				req.ImageSource = fallbackSource
				validated = append(validated, req)
				log.Printf("配图需求已替换为允许的方式, position=%d, fallback=%s",
					req.Position, fallbackSource)
			}
		}
	}

	return validated
}

// ExecutePhase1 阶段1：生成标题方案
func (s *ArticleAgentService) ExecutePhase1(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("阶段1：开始生成标题方案, taskId=%s", state.TaskID)

	if err := s.agent1GenerateTitleOptions(ctx, state); err != nil {
		return fmt.Errorf("agent1 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":         common.SSEMsgAgent1Complete,
		"titleOptions": state.TitleOptions,
	})

	log.Printf("阶段1：标题方案生成完成, taskId=%s, optionsCount=%d", state.TaskID, len(state.TitleOptions))
	return nil
}

// ExecutePhase2 阶段2：生成大纲
func (s *ArticleAgentService) ExecutePhase2(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("阶段2：开始生成大纲, taskId=%s", state.TaskID)

	if err := s.agent2GenerateOutlineStream(ctx, state); err != nil {
		return fmt.Errorf("agent2 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":    common.SSEMsgAgent2Complete,
		"outline": state.Outline.Sections,
	})

	log.Printf("阶段2：大纲生成完成, taskId=%s", state.TaskID)
	return nil
}

// ExecutePhase3 阶段3：生成正文+配图
func (s *ArticleAgentService) ExecutePhase3(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("阶段3：开始生成正文+配图, taskId=%s", state.TaskID)

	s.executeWebSearch(ctx, state)

	log.Printf("智能体3：开始生成正文, taskId=%s", state.TaskID)
	if err := s.agent3GenerateContent(ctx, state); err != nil {
		return fmt.Errorf("agent3 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type": common.SSEMsgAgent3Complete,
	})

	log.Printf("智能体4：开始分析配图需求, taskId=%s", state.TaskID)
	if err := s.agent4AnalyzeImageRequirements(ctx, state); err != nil {
		return fmt.Errorf("agent4 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":              common.SSEMsgAgent4Complete,
		"imageRequirements": state.ImageRequirements,
	})

	log.Printf("智能体5：开始生成配图, taskId=%s", state.TaskID)
	if err := s.agent5GenerateImages(ctx, state); err != nil {
		return fmt.Errorf("agent5 failed: %w", err)
	}
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":   common.SSEMsgAgent5Complete,
		"images": state.Images,
	})

	log.Printf("开始图文合成, taskId=%s", state.TaskID)
	s.mergeImagesIntoContent(state)
	s.sendMessage(state.TaskID, map[string]interface{}{
		"type":        common.SSEMsgMergeComplete,
		"fullContent": state.FullContent,
	})

	log.Printf("阶段3：正文生成完成, taskId=%s", state.TaskID)
	return nil
}

// agent1GenerateTitleOptions 智能体1：生成标题方案（3-5个，使用 eino）
func (s *ArticleAgentService) agent1GenerateTitleOptions(ctx context.Context, state *aimodel.ArticleState) error {
	startTime := time.Now()
	agentLog := &aimodel.AgentLog{
		TaskID:    state.TaskID,
		AgentName: "agent1_generate_titles",
		StartTime: startTime,
		Status:    "RUNNING",
	}

	defer func() {
		endTime := time.Now()
		agentLog.EndTime = &endTime
		duration := int(time.Since(startTime).Milliseconds())
		agentLog.DurationMs = &duration
		s.agentLogService.SaveLogAsync(agentLog)
	}()

	prompt := strings.ReplaceAll(common.Agent1TitlePrompt, "{topic}", state.Topic)
	prompt = strings.ReplaceAll(prompt, "{referenceMaterialsSection}", common.BuildTextOnlyReferenceSection(state.ReferenceMaterials))
	prompt = strings.ReplaceAll(prompt, "{memoryContext}", state.MemoryInjection) // [NEW]
	prompt += s.getStylePrompt(state.Style)
	agentLog.Prompt = &prompt

	log.Printf("智能体1：发送请求到 LLM, promptLength=%d", len(prompt))

	msg, err := s.chatModel.Generate(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		log.Printf("智能体1：LLM 调用失败, error=%v", err)
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("LLM call failed: %w", err)
	}

	// 采集 Token 用量
	if msg != nil && msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
		state.AddTokenUsage(msg.ResponseMeta.Usage.PromptTokens,
			msg.ResponseMeta.Usage.CompletionTokens,
			msg.ResponseMeta.Usage.TotalTokens)
	}

	content := msg.Content
	log.Printf("智能体1：收到响应, contentLength=%d", len(content))

	var titleOptions []aimodel.TitleOption
	if err := json.Unmarshal([]byte(content), &titleOptions); err != nil {
		log.Printf("智能体1：标题方案解析失败, content=%s", content)
		agentLog.Status = "FAILED"
		errMsg := "parse title options: " + err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("parse title options: %w", err)
	}

	state.TitleOptions = titleOptions
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"optionsCount": len(titleOptions),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	return nil
}

// AiModifyOutline AI 修改大纲（使用 eino）
func (s *ArticleAgentService) AiModifyOutline(ctx context.Context, taskID, mainTitle, subTitle string, currentOutline []aimodel.OutlineSection, modifySuggestion string, referenceMaterials []aimodel.ReferenceMaterial) ([]aimodel.OutlineSection, error) {
	startTime := time.Now()
	agentLog := &aimodel.AgentLog{
		TaskID:    taskID,
		AgentName: "ai_modify_outline",
		StartTime: startTime,
		Status:    "RUNNING",
	}

	defer func() {
		endTime := time.Now()
		agentLog.EndTime = &endTime
		duration := int(time.Since(startTime).Milliseconds())
		agentLog.DurationMs = &duration
		s.agentLogService.SaveLogAsync(agentLog)
	}()

	currentOutlineJSON, _ := json.Marshal(currentOutline)
	inputDataJSON, _ := json.Marshal(map[string]interface{}{
		"outlineSectionsCount": len(currentOutline),
	})
	inputDataStr := string(inputDataJSON)
	agentLog.InputData = &inputDataStr

	prompt := common.AiModifyOutlinePrompt
	prompt = strings.ReplaceAll(prompt, "{mainTitle}", mainTitle)
	prompt = strings.ReplaceAll(prompt, "{subTitle}", subTitle)
	prompt = strings.ReplaceAll(prompt, "{currentOutline}", string(currentOutlineJSON))
	prompt = strings.ReplaceAll(prompt, "{modifySuggestion}", modifySuggestion)
	prompt = strings.ReplaceAll(prompt, "{referenceMaterialsFullSection}", common.BuildFullReferenceSection(referenceMaterials))
	agentLog.Prompt = &prompt

	msg, err := s.chatModel.Generate(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		return nil, fmt.Errorf("LLM call failed: %w", err)
	}

	content := msg.Content

	var outlineResult aimodel.OutlineResult
	if err := json.Unmarshal([]byte(content), &outlineResult); err != nil {
		agentLog.Status = "FAILED"
		errMsg := "parse outline: " + err.Error()
		agentLog.ErrorMessage = &errMsg
		return nil, fmt.Errorf("parse outline: %w", err)
	}

	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"sectionsCount": len(outlineResult.Sections),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	return outlineResult.Sections, nil
}

// buildSearchResultsSection 构建搜索结果注入文本
func (s *ArticleAgentService) buildSearchResultsSection(results []aimodel.SearchResult) string {
	if len(results) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString(common.SearchResultsSection)

	var searchContent strings.Builder
	for i, r := range results {
		searchContent.WriteString(fmt.Sprintf("%d. 【%s】%s\n   来源: %s\n", i+1, r.Title, r.Content, r.URL))
	}

	return strings.ReplaceAll(sb.String(), "{searchResults}", searchContent.String())
}

// getStylePrompt 根据风格获取对应的 Prompt 附加内容
func (s *ArticleAgentService) getStylePrompt(style string) string {
	if style == "" {
		return ""
	}

	switch style {
	case common.ArticleStyleTech:
		return common.StyleTechPrompt
	case common.ArticleStyleEmotional:
		return common.StyleEmotionalPrompt
	case common.ArticleStyleEducational:
		return common.StyleEducationalPrompt
	case common.ArticleStyleHumorous:
		return common.StyleHumorousPrompt
	default:
		return ""
	}
}
