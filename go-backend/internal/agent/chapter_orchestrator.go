package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/yupi/ai-passage-creator/internal/agent/agents"
	"github.com/yupi/ai-passage-creator/internal/agent/tools"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// ChapterOrchestrator 章节并行编排器
// 将大纲拆分为 N 个章节子任务，通过 Worker Pool 并发执行
// 每个子任务执行完整的"写正文 → 配图分析 → 配图生成"流水线
type ChapterOrchestrator struct {
	cfg             *config.Config
	chatModel       model.ToolCallingChatModel
	agentLogService *service.AgentLogService
	sseManager      *common.SSEManager
	imageStrategy   *service.ImageServiceStrategy
	searchService   *service.WebSearchService

	// Worker Pool 配置
	maxConcurrency int // 最大并发章节数，默认 2
}

// NewChapterOrchestrator 创建章节编排器
func NewChapterOrchestrator(
	cfg *config.Config,
	chatModel model.ToolCallingChatModel,
	agentLogService *service.AgentLogService,
	sseManager *common.SSEManager,
	imageStrategy *service.ImageServiceStrategy,
	searchService *service.WebSearchService,
) *ChapterOrchestrator {
	maxConcurrency := 2
	if cfg.Generation.MaxChapterConcurrency > 0 {
		maxConcurrency = cfg.Generation.MaxChapterConcurrency
	}

	return &ChapterOrchestrator{
		cfg:             cfg,
		chatModel:       chatModel,
		agentLogService: agentLogService,
		sseManager:      sseManager,
		imageStrategy:   imageStrategy,
		searchService:   searchService,
		maxConcurrency:  maxConcurrency,
	}
}

// Execute 执行章节并行编排
// 这是 eino Graph 的 Lambda 节点函数
func (o *ChapterOrchestrator) Execute(ctx context.Context, state *aimodel.ArticleState) error {
	sections := state.Outline.Sections
	if len(sections) == 0 {
		return fmt.Errorf("大纲章节为空")
	}

	log.Printf("ChapterOrchestrator: 开始并行处理 %d 个章节, 并发度=%d",
		len(sections), o.maxConcurrency)

	// 初始化章节结果 map
	state.ChapterResults = make(map[int]*aimodel.ChapterResult)

	// 构建每章节上下文（前置章节摘要）
	o.buildChapterContexts(state)

	// 创建结果收集 channel（带序号）
	numSections := len(sections)
	resultCh := make(chan *aimodel.ChapterResult, numSections)

	// 创建 semaphore 控制并发度
	sem := make(chan struct{}, o.maxConcurrency)

	// 启动所有章节 worker
	var wg sync.WaitGroup
	for _, section := range sections {
		wg.Add(1)
		go func(sec aimodel.OutlineSection) {
			defer wg.Done()

			// 获取 semaphore 许可（阻塞直到有空闲 worker）
			sem <- struct{}{}
			defer func() { <-sem }()

			// 执行单章节流水线
			result := o.processChapter(ctx, state, sec)
			resultCh <- result
		}(section)
	}

	// 等待所有 worker 完成
	go func() {
		wg.Wait()
		close(resultCh)
	}()

	// 收集结果
	for result := range resultCh {
		state.ChapterResults[result.Section] = result
		log.Printf("ChapterOrchestrator: 章节 %d (%s) 完成, status=%s",
			result.Section, result.Title, result.Status)
	}

	// 验证所有章节都成功
	for i := 1; i <= numSections; i++ {
		if _, ok := state.ChapterResults[i]; !ok {
			return fmt.Errorf("章节 %d 结果缺失", i)
		}
	}

	log.Printf("ChapterOrchestrator: 所有 %d 个章节并行处理完成", numSections)
	return nil
}

// processChapter 处理单个章节的完整流水线
func (o *ChapterOrchestrator) processChapter(
	ctx context.Context,
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
) *aimodel.ChapterResult {

	result := &aimodel.ChapterResult{
		Section: section.Section,
		Title:   section.Title,
		Status:  aimodel.ChapterStatusGenerating,
	}

	log.Printf("章节 %d (%s): 开始处理", section.Section, section.Title)

	// 获取前置章节上下文
	prevContext := ""
	if ctxMap, ok := state.ChapterContexts[section.Section]; ok {
		prevContext = ctxMap
	}

	// 通知前端：该章节开始生成
	if o.sseManager != nil {
		o.sseManager.Send(state.TaskID, map[string]interface{}{
			"type":         common.SSEMsgChapterStart,
			"section":      section.Section,
			"sectionTitle": section.Title,
		})
	}

	// === Step 1: 生成章节正文 ===
	content, err := o.generateSectionContent(ctx, state, section, prevContext)
	if err != nil {
		result.Status = aimodel.ChapterStatusFailed
		result.Content = fmt.Sprintf("## %s\n\n> 该章节生成失败，请手动编辑。\n\n", section.Title)
		log.Printf("章节 %d: 正文生成失败: %v", section.Section, err)
		return result
	}
	result.Content = content
	result.Status = aimodel.ChapterStatusContentDone

	// 通知前端：该章节正文完成
	if o.sseManager != nil {
		o.sseManager.Send(state.TaskID, map[string]interface{}{
			"type":         common.SSEMsgChapterContentDone,
			"section":      section.Section,
			"sectionTitle": section.Title,
			"content":      content,
		})
	}

	// === Step 2: 分析该章节配图需求 ===
	imagePerChapter := true
	if !o.cfg.Generation.ImagePerChapterEnabled {
		imagePerChapter = false
	}

	if imagePerChapter {
		imageReqs, contentWithPlaceholders, err := o.analyzeSectionImages(ctx, state, section, content)
		if err != nil {
			log.Printf("章节 %d: 配图分析失败（非致命）: %v", section.Section, err)
			// 配图分析失败不阻断流程，使用原始内容
			result.ContentWithPlaceholders = content
			result.Images = []aimodel.ImageResult{}
			result.Status = aimodel.ChapterStatusImagesDone
			return result
		}
		result.ImageRequirements = imageReqs
		result.ContentWithPlaceholders = contentWithPlaceholders

		// 通知前端：该章节配图分析完成
		if o.sseManager != nil {
			o.sseManager.Send(state.TaskID, map[string]interface{}{
				"type":              common.SSEMsgChapterImageAnalysis,
				"section":           section.Section,
				"imageRequirements": imageReqs,
			})
		}

		// === Step 3: 生成该章节配图 ===
		if len(imageReqs) > 0 {
			// 通知前端开始生成配图
			if o.sseManager != nil {
				o.sseManager.Send(state.TaskID, map[string]interface{}{
					"type":       common.SSEMsgChapterImageGenerating,
					"section":    section.Section,
					"imageCount": len(imageReqs),
				})
			}

			images := o.generateSectionImages(ctx, state, imageReqs, section.Section)
			result.Images = images
		} else {
			result.Images = []aimodel.ImageResult{}
		}
	} else {
		// 不启用边写边配图，保持原始内容
		result.ContentWithPlaceholders = content
		result.Images = []aimodel.ImageResult{}
	}

	result.Status = aimodel.ChapterStatusImagesDone

	return result
}

// generateSectionContent 为单个章节生成正文
// 为每个章节创建独立的 ChatModelAgent（ReAct + 3 Tools）
func (o *ChapterOrchestrator) generateSectionContent(
	ctx context.Context,
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
	prevContext string,
) (string, error) {

	// 创建该章节专用的 Tools（绑定章节级 taskID 和序号）
	webSearchTool := tools.NewWebSearchTool(o.searchService, o.sseManager)
	webSearchTool.SetTaskID(state.TaskID)
	webSearchTool.SetSectionIndex(section.Section)

	factCheckTool := tools.NewFactCheckTool(o.chatModel)
	factCheckTool.SetTaskID(state.TaskID)
	factCheckTool.SetSectionIndex(section.Section)

	seoTool := tools.NewSEOTool(o.chatModel)
	seoTool.SetTaskID(state.TaskID)
	seoTool.SetSectionIndex(section.Section)

	// 构建系统指令（单章节版本）
	instruction := o.buildSectionInstruction(state, section, prevContext)

	// 构建用户消息
	userMessage := o.buildSectionUserMessage(state, section, prevContext)

	// 创建 ChatModelAgent
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Model:       o.chatModel,
		Instruction: instruction,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{webSearchTool, factCheckTool, seoTool},
			},
		},
		MaxIterations: 3, // 单章节减少 ReAct 轮次
	})
	if err != nil {
		return "", fmt.Errorf("创建章节 ChatModelAgent 失败: %w", err)
	}

	// 执行
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})
	iter := runner.Query(ctx, userMessage)

	// 消费流式事件
	var fullContent strings.Builder
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}

		if event.Err != nil {
			log.Printf("章节 %d: Agent 事件错误: %v", section.Section, event.Err)
			continue
		}

		// 处理输出消息
		if event.Output != nil && event.Output.MessageOutput != nil {
			msgVariant := event.Output.MessageOutput

			// Tool 调用事件
			if msgVariant.Role == schema.Tool {
				o.handleToolEvent(state.TaskID, section.Section, msgVariant)
				// 记录工具调用
				state.AddToolCall(fmt.Sprintf("ch%d_writer", section.Section), msgVariant.ToolName)
				continue
			}

			// LLM 流式输出
			if msgVariant.IsStreaming && msgVariant.MessageStream != nil {
				var lastChunk *schema.Message
				for {
					chunk, err := msgVariant.MessageStream.Recv()
					if err != nil {
						break
					}
					text := chunk.Content
					fullContent.WriteString(text)
					lastChunk = chunk

					// 推送章节级流式内容
					if o.sseManager != nil {
						o.sseManager.Send(state.TaskID, map[string]interface{}{
							"type":    common.SSEMsgChapterStreaming,
							"section": section.Section,
							"content": text,
						})
					}
				}
				// 采集流式 Token 用量
				if lastChunk != nil && lastChunk.ResponseMeta != nil && lastChunk.ResponseMeta.Usage != nil {
					state.AddTokenUsage(lastChunk.ResponseMeta.Usage.PromptTokens,
						lastChunk.ResponseMeta.Usage.CompletionTokens,
						lastChunk.ResponseMeta.Usage.TotalTokens)
				}
			} else if msgVariant.Message != nil {
				text := msgVariant.Message.Content
				if text != "" {
					fullContent.WriteString(text)
					if o.sseManager != nil {
						o.sseManager.Send(state.TaskID, map[string]interface{}{
							"type":    common.SSEMsgChapterStreaming,
							"section": section.Section,
							"content": text,
						})
					}
				}
				// 采集 Token 用量（非流式消息）
				if msgVariant.Message.ResponseMeta != nil && msgVariant.Message.ResponseMeta.Usage != nil {
					state.AddTokenUsage(msgVariant.Message.ResponseMeta.Usage.PromptTokens,
						msgVariant.Message.ResponseMeta.Usage.CompletionTokens,
						msgVariant.Message.ResponseMeta.Usage.TotalTokens)
				}
			}
		}
	}

	return fullContent.String(), nil
}

// handleToolEvent 处理 Tool 调用事件并发送 SSE
func (o *ChapterOrchestrator) handleToolEvent(taskID string, sectionIndex int, msgVariant *adk.TypedMessageVariant[*schema.Message]) {
	toolName := msgVariant.ToolName
	log.Printf("ChapterOrchestrator: 章节 %d 工具 %s 执行完成", sectionIndex, toolName)

	var sseType string
	switch toolName {
	case "web_search":
		sseType = common.SSEMsgSearchToolCall
	case "fact_check":
		sseType = common.SSEMsgFactCheckCall
	case "seo_optimize":
		sseType = common.SSEMsgSEOCall
	}

	if sseType != "" && o.sseManager != nil {
		o.sseManager.Send(taskID, map[string]interface{}{
			"type":    sseType,
			"section": sectionIndex,
			"tool":    toolName,
		})
	}
}

// buildSectionInstruction 构建单章节系统指令
func (o *ChapterOrchestrator) buildSectionInstruction(
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
	prevContext string,
) string {

	pointsText := ""
	for _, p := range section.Points {
		pointsText += fmt.Sprintf("- %s\n", p)
	}

	prevSectionHint := ""
	if prevContext != "" {
		prevSectionHint = fmt.Sprintf(`
## 前文章节摘要（用于保持连贯性）
%s

请在写作时注意与前文的逻辑衔接，自然地过渡到本章节内容。`, prevContext)
	}

	return fmt.Sprintf(`你是一位资深的自媒体文章创作者，擅长撰写%s风格的高质量文章。

你的任务：撰写文章的第 %d 个章节「%s」。

## 本章要点
%s
## 文章整体信息
- 主标题：%s
- 副标题：%s
- 文章风格：%s
%s
## 写作要求
- 只写本章节内容（约 300-800 字），不要写文章标题或其他章节
- 语言自然流畅，避免AI生成感
- 合理使用 Markdown 段落格式（用 ## 开头写章节标题）
- 适当引用数据和案例增强说服力
- 确保所有引用的数据、事实、年份等信息准确无误

你有 3 个工具可用：web_search（联网搜索）、fact_check（事实核查）、seo_optimize（SEO优化）。
如需数据支撑或事实确认，请主动调用工具。`,
		state.Style, section.Section, section.Title,
		pointsText,
		state.Title.MainTitle, state.Title.SubTitle, state.Style,
		prevSectionHint,
	)
}

// buildSectionUserMessage 构建单章节用户消息
func (o *ChapterOrchestrator) buildSectionUserMessage(
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
	prevContext string,
) string {
	return fmt.Sprintf(`请开始撰写文章的第 %d 个章节「%s」。

按照推荐工作流程：先写正文，必要时搜索，核查关键事实，优化 SEO。`, section.Section, section.Title)
}

// analyzeSectionImages 分析单个章节的配图需求
func (o *ChapterOrchestrator) analyzeSectionImages(
	ctx context.Context,
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
	content string,
) ([]aimodel.ImageRequirement, string, error) {

	// 构建描述和指南
	enabledMethods := state.EnabledImageMethods
	availableMethods := o.buildAvailableMethodsDescription(enabledMethods)
	methodUsageGuide := o.buildMethodUsageGuide(enabledMethods)

	prompt := strings.ReplaceAll(common.Agent4ImageRequirementsPrompt, "{mainTitle}",
		fmt.Sprintf("%s - %s", state.Title.MainTitle, section.Title))
	prompt = strings.ReplaceAll(prompt, "{content}", content)
	prompt = strings.ReplaceAll(prompt, "{availableMethods}", availableMethods)
	prompt = strings.ReplaceAll(prompt, "{methodUsageGuide}", methodUsageGuide)

	msg, err := o.chatModel.Generate(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		return nil, content, err
	}

	// 采集 Token 用量
	if msg != nil && msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
		state.AddTokenUsage(msg.ResponseMeta.Usage.PromptTokens,
			msg.ResponseMeta.Usage.CompletionTokens,
			msg.ResponseMeta.Usage.TotalTokens)
	}

	var result struct {
		ContentWithPlaceholders string                     `json:"contentWithPlaceholders"`
		ImageRequirements       []aimodel.ImageRequirement `json:"imageRequirements"`
	}
	if err := json.Unmarshal([]byte(msg.Content), &result); err != nil {
		return nil, content, fmt.Errorf("parse image requirements: %w", err)
	}

	// 调整占位符编号，加上章节前缀避免冲突
	result.ContentWithPlaceholders = o.prefixPlaceholders(result.ContentWithPlaceholders, section.Section)
	for i := range result.ImageRequirements {
		result.ImageRequirements[i].PlaceholderID = fmt.Sprintf("{{IMAGE_PLACEHOLDER_%d_%d}}",
			section.Section, result.ImageRequirements[i].Position)
		result.ImageRequirements[i].SectionIndex = section.Section
	}

	return result.ImageRequirements, result.ContentWithPlaceholders, nil
}

// prefixPlaceholders 为占位符添加章节前缀
func (o *ChapterOrchestrator) prefixPlaceholders(content string, section int) string {
	oldPattern := "{{IMAGE_PLACEHOLDER_"
	newPattern := fmt.Sprintf("{{IMAGE_PLACEHOLDER_%d_", section)
	return strings.ReplaceAll(content, oldPattern, newPattern)
}

// generateSectionImages 为一个章节并发生成所有配图
func (o *ChapterOrchestrator) generateSectionImages(
	ctx context.Context,
	state *aimodel.ArticleState,
	requirements []aimodel.ImageRequirement,
	sectionIndex int,
) []aimodel.ImageResult {

	if len(requirements) == 0 {
		return []aimodel.ImageResult{}
	}

	numImages := len(requirements)
	resultCh := make(chan aimodel.ImageResult, numImages)
	sem := make(chan struct{}, 2) // 每章节最多 2 张图并发

	var wg sync.WaitGroup
	for i, req := range requirements {
		wg.Add(1)
		go func(idx int, r aimodel.ImageRequirement) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			imageReq := &aimodel.ImageRequest{
				Keywords: r.Keywords,
				Prompt:   r.Prompt,
				Position: r.Position,
				Type:     r.Type,
			}

			result, err := o.imageStrategy.GetImageAndUpload(r.ImageSource, imageReq)
			if err != nil {
				log.Printf("章节配图失败: section=%d, position=%d, error=%v",
					sectionIndex, r.Position, err)
				result = &aimodel.ImageStrategyResult{
					URL:    fmt.Sprintf("https://picsum.photos/800/600?random=%d", idx),
					Method: "FALLBACK",
				}
			}

			imageResult := aimodel.ImageResult{
				Position:      r.Position,
				URL:           result.URL,
				Method:        result.Method,
				Keywords:      r.Keywords,
				SectionTitle:  r.SectionTitle,
				Description:   r.Type,
				PlaceholderID: r.PlaceholderID,
			}
			resultCh <- imageResult

			// 每张图完成立刻推送
			if o.sseManager != nil {
				o.sseManager.Send(state.TaskID, map[string]interface{}{
					"type":    common.SSEMsgImageComplete,
					"section": sectionIndex,
					"image":   imageResult,
				})
			}

		}(i, req)
	}

	go func() {
		wg.Wait()
		close(resultCh)
	}()

	var images []aimodel.ImageResult
	for img := range resultCh {
		images = append(images, img)
	}

	// 按 position 排序
	sort.Slice(images, func(i, j int) bool {
		return images[i].Position < images[j].Position
	})

	return images
}

// buildChapterContexts 为每个章节构建前置上下文
func (o *ChapterOrchestrator) buildChapterContexts(state *aimodel.ArticleState) {
	state.ChapterContexts = make(map[int]string)

	sections := state.Outline.Sections
	for i, section := range sections {
		if i == 0 {
			state.ChapterContexts[section.Section] = ""
			continue
		}

		prev := sections[i-1]
		context := fmt.Sprintf("前一章节「%s」要点：%s",
			prev.Title, strings.Join(prev.Points, "；"))
		state.ChapterContexts[section.Section] = context
	}
}

// buildAvailableMethodsDescription 构建可用配图方式说明
func (o *ChapterOrchestrator) buildAvailableMethodsDescription(enabledMethods []string) string {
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
func (o *ChapterOrchestrator) buildMethodUsageGuide(enabledMethods []string) string {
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
			guide.WriteString("- PEXELS: 提供英文搜索关键词(keywords)，要准确、具体。prompt 留空。\n")
		case common.ImageMethodNanoBanana:
			guide.WriteString("- NANO_BANANA: 提供详细的英文/中文生图提示词(prompt)，描述场景、风格、细节（qwen-image-2.0）。keywords 留空。\n")
		case common.ImageMethodMermaid:
			guide.WriteString("- MERMAID: 在 prompt 字段生成完整的 Mermaid 代码（如流程图、架构图）。keywords 留空。\n")
		case common.ImageMethodIconify:
			guide.WriteString("- ICONIFY: 提供英文图标关键词(keywords)，如：check、arrow、star、heart。prompt 留空。\n")
		case common.ImageMethodEmojiPack:
			guide.WriteString("- EMOJI_PACK: 提供中文或英文关键词(keywords)描述表情内容。prompt 留空。系统会自动添加\"表情包\"搜索。\n")
		case common.ImageMethodSVGDiagram:
			guide.WriteString("- SVG_DIAGRAM: 在 prompt 字段描述示意图需求（中文），说明要表达的概念和关系。keywords 留空。\n")
			guide.WriteString("  示例：绘制思维导图样式的图，中心是\"自律\"，周围4个分支：习惯、环境、反馈、系统\n")
		}
	}

	return guide.String()
}

// ContentMergerAgent 章节内容合并 Agent（升级版）
// 将 ChapterResults 按 Section 序号排序，合并为完整文章
type ContentMergerAgent struct {
	agentLogService *service.AgentLogService
}

// NewContentMergerAgent 创建章节内容合并 Agent
func NewContentMergerAgent(agentLogService *service.AgentLogService) *ContentMergerAgent {
	return &ContentMergerAgent{
		agentLogService: agentLogService,
	}
}

// Execute 执行章节合并任务
func (m *ContentMergerAgent) Execute(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("ContentMergerAgent (章节版): 开始合并 %d 个章节", len(state.ChapterResults))

	// 按 section 序号排序
	sections := state.Outline.Sections
	sort.Slice(sections, func(i, j int) bool {
		return sections[i].Section < sections[j].Section
	})

	var fullContent strings.Builder
	var allImages []aimodel.ImageResult
	var allImageRequirements []aimodel.ImageRequirement

	for _, section := range sections {
		result, ok := state.ChapterResults[section.Section]
		if !ok || result.Status == aimodel.ChapterStatusFailed {
			if result != nil && result.Content != "" {
				// 失败的章节使用占位内容
				fullContent.WriteString(result.Content)
				fullContent.WriteString("\n\n")
			}
			log.Printf("ContentMergerAgent: 章节 %d 缺失或失败，跳过", section.Section)
			continue
		}

		// 使用含占位符的版本
		chapterContent := result.ContentWithPlaceholders
		if chapterContent == "" {
			chapterContent = result.Content
		}

		// 做占位符替换
		for _, img := range result.Images {
			if img.PlaceholderID != "" {
				imageMarkdown := fmt.Sprintf("![%s](%s)", img.Description, img.URL)
				chapterContent = strings.ReplaceAll(chapterContent, img.PlaceholderID, imageMarkdown)
			}
		}

		fullContent.WriteString(chapterContent)
		fullContent.WriteString("\n\n")

		allImages = append(allImages, result.Images...)
		allImageRequirements = append(allImageRequirements, result.ImageRequirements...)
	}

	state.Content = fullContent.String()
	state.FullContent = fullContent.String() // 已含配图
	state.Images = allImages
	state.ImageRequirements = allImageRequirements

	log.Printf("ContentMergerAgent (章节版): 合并完成, 全文长度=%d, 图片数=%d",
		len(state.FullContent), len(allImages))
	return nil
}

// 确保 ContentAgentWithTool 被引用（避免 import 未使用）
var _ = (*agents.ContentAgentWithTool)(nil)
