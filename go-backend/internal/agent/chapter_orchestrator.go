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
	"github.com/yupi/ai-passage-creator/internal/memory"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// ChapterOrchestrator 章节并行编排器
// 将大纲拆分为 N 个章节子任务，通过 Worker Pool 并发执行
// 每个子任务执行完整的"写正文 → 配图分析 → 配图生成"流水线
// 升级：支持检查点断点续传，每完成一个步骤即持久化
type ChapterOrchestrator struct {
	cfg             *config.Config
	chatModel       model.ToolCallingChatModel
	agentLogService *service.AgentLogService
	sseManager      *common.SSEManager
	imageStrategy   *service.ImageServiceStrategy
	searchService   *service.WebSearchService
	checkpointSvc   *service.CheckpointService // 检查点服务
	memoryService   *service.MemoryService     // [NEW] 记忆服务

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
	checkpointSvc *service.CheckpointService,
	memoryService *service.MemoryService, // [NEW]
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
		checkpointSvc:   checkpointSvc,
		memoryService:   memoryService,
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

// RegenerateSingleChapter 重新生成单个章节（含连贯性检查）
// supplementInfo: 用户补充信息，注入到生成 prompt 中
func (o *ChapterOrchestrator) RegenerateSingleChapter(
	ctx context.Context,
	state *aimodel.ArticleState,
	sectionIndex int,
	supplementInfo string,
) (*aimodel.ChapterResult, error) {

	// 找到目标章节
	var targetSection *aimodel.OutlineSection
	sections := state.Outline.Sections
	for i := range sections {
		if sections[i].Section == sectionIndex {
			targetSection = &sections[i]
			break
		}
	}
	if targetSection == nil {
		return nil, fmt.Errorf("章节 %d 不存在", sectionIndex)
	}

	taskID := state.TaskID

	// 通知前端：开始重生成
	if o.sseManager != nil {
		o.sseManager.Send(taskID, map[string]interface{}{
			"type":         common.SSEMsgChapterStart,
			"section":      sectionIndex,
			"sectionTitle": targetSection.Title,
		})
	}

	// 构建前后章节上下文
	prevContext := o.buildRegenerationContext(state, sectionIndex)

	// 生成章节内容（注入补充信息）
	content, err := o.generateSectionContentWithSupplement(
		ctx, state, *targetSection, prevContext, supplementInfo,
	)
	if err != nil {
		log.Printf("RegenerateSingleChapter: 章节 %d 生成失败: %v", sectionIndex, err)
		return &aimodel.ChapterResult{
			Section: sectionIndex,
			Title:   targetSection.Title,
			Status:  aimodel.ChapterStatusFailed,
			Content: fmt.Sprintf("## %s\n\n> 该章节重生成失败，请重试。\n\n", targetSection.Title),
		}, err
	}

	result := &aimodel.ChapterResult{
		Section: sectionIndex,
		Title:   targetSection.Title,
		Content: content,
		Status:  aimodel.ChapterStatusContentDone,
	}

	// 连贯性检查
	if o.sseManager != nil {
		o.sseManager.Send(taskID, map[string]interface{}{
			"type":    common.SSEMsgCoherenceCheck,
			"section": sectionIndex,
		})
	}

	needAdjust, adjustedContent := o.checkCoherence(ctx, state, sectionIndex, content)
	if needAdjust {
		result.Content = adjustedContent
		content = adjustedContent
		log.Printf("RegenerateSingleChapter: 章节 %d 过渡句已微调", sectionIndex)
	}

	// 配图分析 + 生成（与 processChapter 保持一致的流水线）
	imagePerChapter := o.cfg.Generation.ImagePerChapterEnabled
	if imagePerChapter {
		imageReqs, contentWithPlaceholders, _ := o.doAnalyzeImages(ctx, state, *targetSection, result)
		if len(imageReqs) > 0 {
			result.ImageRequirements = imageReqs
			result.ContentWithPlaceholders = contentWithPlaceholders
			images := o.doGenerateImages(ctx, state, imageReqs, sectionIndex)
			result.Images = images
			// 替换占位符为实际图片
			finalContent := contentWithPlaceholders
			if finalContent == "" {
				finalContent = content
			}
			for _, img := range images {
				if img.PlaceholderID != "" {
					imageMarkdown := fmt.Sprintf("![%s](%s)", img.Description, img.URL)
					finalContent = strings.ReplaceAll(finalContent, img.PlaceholderID, imageMarkdown)
				}
			}
			result.Content = finalContent
			result.Status = aimodel.ChapterStatusImagesDone
		}
	}

	// 重生成完成，预览事件由 service 层统一发送（含 isPreview 标记）

	return result, nil
}

// processChapter 处理单个章节的完整流水线
// 升级：支持检查点断点续传，每完成一个步骤即持久化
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

	taskID := state.TaskID
	log.Printf("章节 %d (%s): 开始处理", section.Section, section.Title)

	// 获取前置章节上下文
	prevContext := ""
	if ctxMap, ok := state.ChapterContexts[section.Section]; ok {
		prevContext = ctxMap
	}

	// 通知前端：该章节开始生成
	if o.sseManager != nil {
		o.sseManager.Send(taskID, map[string]interface{}{
			"type":         common.SSEMsgChapterStart,
			"section":      section.Section,
			"sectionTitle": section.Title,
		})
	}

	// === Step 1: 生成章节正文（检查点驱动）===
	contentCPKey := aimodel.ChapterCheckpointKey(section.Section, "CONTENT")
	if o.isCPDone(taskID, contentCPKey) {
		// 从检查点恢复
		var cpData aimodel.ChapterContentCP
		if err := o.checkpointSvc.LoadCheckpoint(taskID, contentCPKey, &cpData); err == nil {
			result.Content = cpData.Content
			result.Status = aimodel.ChapterStatusContentDone
			log.Printf("章节 %d: 从检查点恢复正文, 长度=%d", section.Section, len(cpData.Content))
			if o.sseManager != nil {
				o.sseManager.Send(taskID, map[string]interface{}{
					"type":         common.SSEMsgChapterSkipped,
					"section":      section.Section,
					"sectionTitle": section.Title,
					"step":         "CONTENT",
				})
				// 也推送已完成内容
				o.sseManager.Send(taskID, map[string]interface{}{
					"type":         common.SSEMsgChapterContentDone,
					"section":      section.Section,
					"sectionTitle": section.Title,
					"content":      cpData.Content,
				})
			}
		} else {
			log.Printf("章节 %d: 检查点数据损坏，重新生成正文: %v", section.Section, err)
			content, err := o.generateSectionContent(ctx, state, section, prevContext)
			if err != nil {
				result.Status = aimodel.ChapterStatusFailed
				result.Content = fmt.Sprintf("## %s\n\n> 该章节生成失败，请手动编辑。\n\n", section.Title)
				return result
			}
			result.Content = content
			o.saveContentCP(taskID, contentCPKey, content)
			result.Status = aimodel.ChapterStatusContentDone
			o.sendContentDoneSSE(taskID, section, content)
		}
	} else {
		// 正常生成
		content, err := o.generateSectionContent(ctx, state, section, prevContext)
		if err != nil {
			result.Status = aimodel.ChapterStatusFailed
			result.Content = fmt.Sprintf("## %s\n\n> 该章节生成失败，请手动编辑。\n\n", section.Title)
			log.Printf("章节 %d: 正文生成失败: %v", section.Section, err)
			return result
		}
		result.Content = content
		// 写入检查点
		o.saveContentCP(taskID, contentCPKey, content)
		result.Status = aimodel.ChapterStatusContentDone
		o.sendContentDoneSSE(taskID, section, content)
	}

	// === Step 2: 分析该章节配图需求（检查点驱动）===
	imagePerChapter := o.cfg.Generation.ImagePerChapterEnabled

	if imagePerChapter {
		imageReqsCPKey := aimodel.ChapterCheckpointKey(section.Section, "IMAGE_REQS")
		var imageReqs []aimodel.ImageRequirement
		var contentWithPlaceholders string

		if o.isCPDone(taskID, imageReqsCPKey) {
			// 从检查点恢复
			var cpData aimodel.ChapterImageReqsCP
			if err := o.checkpointSvc.LoadCheckpoint(taskID, imageReqsCPKey, &cpData); err == nil {
				imageReqs = cpData.ImageRequirements
				contentWithPlaceholders = cpData.ContentWithPlaceholders
				log.Printf("章节 %d: 从检查点恢复配图需求, 数量=%d", section.Section, len(imageReqs))
				if o.sseManager != nil {
					o.sseManager.Send(taskID, map[string]interface{}{
						"type":              common.SSEMsgChapterImageAnalysis,
						"section":           section.Section,
						"imageRequirements": imageReqs,
					})
				}
			} else {
				// 检查点损坏，重新分析
				imageReqs, contentWithPlaceholders, _ = o.doAnalyzeImages(ctx, state, section, result)
				o.saveImageReqsCP(taskID, imageReqsCPKey, imageReqs, contentWithPlaceholders)
			}
		} else {
			imageReqs, contentWithPlaceholders, _ = o.doAnalyzeImages(ctx, state, section, result)
			if imageReqs != nil {
				o.saveImageReqsCP(taskID, imageReqsCPKey, imageReqs, contentWithPlaceholders)
			}
		}

		result.ImageRequirements = imageReqs
		result.ContentWithPlaceholders = contentWithPlaceholders

		// === Step 3: 生成该章节配图（检查点驱动）===
		if len(imageReqs) > 0 {
			imagesCPKey := aimodel.ChapterCheckpointKey(section.Section, "IMAGES")
			var images []aimodel.ImageResult

			if o.isCPDone(taskID, imagesCPKey) {
				// 从检查点恢复
				var cpData aimodel.ChapterImagesCP
				if err := o.checkpointSvc.LoadCheckpoint(taskID, imagesCPKey, &cpData); err == nil {
					images = cpData.Images
					log.Printf("章节 %d: 从检查点恢复配图, 数量=%d", section.Section, len(images))
					result.Images = images
					// 推送每张已恢复的图片
					for _, img := range images {
						if o.sseManager != nil {
							o.sseManager.Send(taskID, map[string]interface{}{
								"type":    common.SSEMsgImageComplete,
								"section": section.Section,
								"image":   img,
							})
						}
					}
				} else {
					// 检查点损坏，重新生成
					images = o.doGenerateImages(ctx, state, imageReqs, section.Section)
					result.Images = images
					o.saveImagesCP(taskID, imagesCPKey, images)
				}
			} else {
				images = o.doGenerateImages(ctx, state, imageReqs, section.Section)
				result.Images = images
				o.saveImagesCP(taskID, imagesCPKey, images)
			}
		} else {
			result.Images = []aimodel.ImageResult{}
		}
	} else {
		// 不启用边写边配图，保持原始内容
		result.ContentWithPlaceholders = result.Content
		result.Images = []aimodel.ImageResult{}
	}

	result.Status = aimodel.ChapterStatusImagesDone

	return result
}

// === 检查点辅助方法 ===

// isCPDone 判断检查点是否已完成
func (o *ChapterOrchestrator) isCPDone(taskID, key string) bool {
	if o.checkpointSvc == nil {
		return false
	}
	return o.checkpointSvc.IsCheckpointDone(taskID, key)
}

// saveContentCP 保存正文检查点
func (o *ChapterOrchestrator) saveContentCP(taskID, key, content string) {
	if o.checkpointSvc == nil {
		return
	}
	_ = o.checkpointSvc.SaveCheckpoint(taskID, key,
		aimodel.ChapterContentCP{Content: content},
		aimodel.CheckpointStatusDone)
}

// saveImageReqsCP 保存配图需求检查点
func (o *ChapterOrchestrator) saveImageReqsCP(taskID, key string, reqs []aimodel.ImageRequirement, cwp string) {
	if o.checkpointSvc == nil {
		return
	}
	_ = o.checkpointSvc.SaveCheckpoint(taskID, key,
		aimodel.ChapterImageReqsCP{
			ImageRequirements:       reqs,
			ContentWithPlaceholders: cwp,
		},
		aimodel.CheckpointStatusDone)
}

// saveImagesCP 保存配图结果检查点
func (o *ChapterOrchestrator) saveImagesCP(taskID, key string, images []aimodel.ImageResult) {
	if o.checkpointSvc == nil {
		return
	}
	_ = o.checkpointSvc.SaveCheckpoint(taskID, key,
		aimodel.ChapterImagesCP{Images: images},
		aimodel.CheckpointStatusDone)
}

// sendContentDoneSSE 发送正文完成 SSE
func (o *ChapterOrchestrator) sendContentDoneSSE(taskID string, section aimodel.OutlineSection, content string) {
	if o.sseManager != nil {
		o.sseManager.Send(taskID, map[string]interface{}{
			"type":         common.SSEMsgChapterContentDone,
			"section":      section.Section,
			"sectionTitle": section.Title,
			"content":      content,
		})
	}
}

// doAnalyzeImages 执行配图分析（提取自原 processChapter，失败不阻断流程）
func (o *ChapterOrchestrator) doAnalyzeImages(
	ctx context.Context,
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
	result *aimodel.ChapterResult,
) ([]aimodel.ImageRequirement, string, string) {
	imageReqs, contentWithPlaceholders, err := o.analyzeSectionImages(ctx, state, section, result.Content)
	if err != nil {
		log.Printf("章节 %d: 配图分析失败（非致命）: %v", section.Section, err)
		result.Images = []aimodel.ImageResult{}
		result.Status = aimodel.ChapterStatusImagesDone
		return nil, result.Content, ""
	}
	// SSE
	if o.sseManager != nil {
		o.sseManager.Send(state.TaskID, map[string]interface{}{
			"type":              common.SSEMsgChapterImageAnalysis,
			"section":           section.Section,
			"imageRequirements": imageReqs,
		})
	}
	return imageReqs, contentWithPlaceholders, ""
}

// doGenerateImages 执行配图生成（提取自原 processChapter）
func (o *ChapterOrchestrator) doGenerateImages(
	ctx context.Context,
	state *aimodel.ArticleState,
	imageReqs []aimodel.ImageRequirement,
	sectionIndex int,
) []aimodel.ImageResult {
	// 通知前端开始生成配图
	if o.sseManager != nil {
		o.sseManager.Send(state.TaskID, map[string]interface{}{
			"type":       common.SSEMsgChapterImageGenerating,
			"section":    sectionIndex,
			"imageCount": len(imageReqs),
		})
	}

	return o.generateSectionImages(ctx, state, imageReqs, sectionIndex)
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
	// [NEW] 构建中间件列表
	var middlewares []adk.TypedChatModelAgentMiddleware[*schema.Message]
	if o.memoryService != nil {
		phaseCfg := memory.PhasePresets["PHASE3_CONTENT"]
		memMiddleware := memory.NewMemoryMiddleware(o.memoryService, o.chatModel, phaseCfg)
		middlewares = append(middlewares, memMiddleware)
	}

	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Model:       o.chatModel,
		Instruction: instruction,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{webSearchTool, factCheckTool, seoTool},
			},
		},
		MaxIterations: 3,
		Handlers:     middlewares, // [NEW]
	})
	if err != nil {
		return "", fmt.Errorf("创建章节 ChatModelAgent 失败: %w", err)
	}

	// 执行
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})
	// [NEW] 传入 Session Values 供 MemoryMiddleware 使用
	iter := runner.Query(ctx, userMessage,
		adk.WithSessionValues(map[string]any{
			"user_id": state.UserID,
			"task_id": state.TaskID,
			"phase":   "PHASE3_CONTENT",
		}),
	)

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

// generateSectionContentWithSupplement 带补充信息生成章节内容
func (o *ChapterOrchestrator) generateSectionContentWithSupplement(
	ctx context.Context,
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
	prevContext string,
	supplementInfo string,
) (string, error) {

	// 创建章节专用工具
	webSearchTool := tools.NewWebSearchTool(o.searchService, o.sseManager)
	webSearchTool.SetTaskID(state.TaskID)
	webSearchTool.SetSectionIndex(section.Section)

	factCheckTool := tools.NewFactCheckTool(o.chatModel)
	factCheckTool.SetTaskID(state.TaskID)
	factCheckTool.SetSectionIndex(section.Section)

	seoTool := tools.NewSEOTool(o.chatModel)
	seoTool.SetTaskID(state.TaskID)
	seoTool.SetSectionIndex(section.Section)

	// 构建增强指令（含补充信息）
	instruction := o.buildSectionInstructionWithSupplement(state, section, prevContext, supplementInfo)
	userMessage := o.buildSectionUserMessage(state, section, prevContext)

	// 创建 Agent（复用现有中间件逻辑）
	var middlewares []adk.TypedChatModelAgentMiddleware[*schema.Message]
	if o.memoryService != nil {
		phaseCfg := memory.PhasePresets["PHASE3_CONTENT"]
		memMiddleware := memory.NewMemoryMiddleware(o.memoryService, o.chatModel, phaseCfg)
		middlewares = append(middlewares, memMiddleware)
	}

	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Model:        o.chatModel,
		Instruction:  instruction,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{webSearchTool, factCheckTool, seoTool},
			},
		},
		MaxIterations: 3,
		Handlers:      middlewares,
	})
	if err != nil {
		return "", fmt.Errorf("创建重生成 Agent 失败: %w", err)
	}

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})
	iter := runner.Query(ctx, userMessage,
		adk.WithSessionValues(map[string]any{
			"user_id": state.UserID,
			"task_id": state.TaskID,
			"phase":   "PHASE3_CONTENT",
		}),
	)

	// 消费流式事件（与 generateSectionContent 相同的 event loop）
	var fullContent strings.Builder
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Printf("Regen 章节 %d: Agent 事件错误: %v", section.Section, event.Err)
			continue
		}
		if event.Output != nil && event.Output.MessageOutput != nil {
			msgVariant := event.Output.MessageOutput
			if msgVariant.Role == schema.Tool {
				o.handleToolEvent(state.TaskID, section.Section, msgVariant)
				state.AddToolCall(fmt.Sprintf("ch%d_regen_writer", section.Section), msgVariant.ToolName)
				continue
			}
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
					if o.sseManager != nil {
						o.sseManager.Send(state.TaskID, map[string]interface{}{
							"type":    common.SSEMsgChapterStreaming,
							"section": section.Section,
							"content": text,
						})
					}
				}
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
- **严禁输出任何元文本**：不要写"好的，我们来写..."、"让我先..."、"正文："之类的思考或计划，直接输出章节内容
- **第一行必须是 ## 章节标题**，在此之前不要有任何文字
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

// buildSectionInstructionWithSupplement 构建含补充信息的单章节系统指令
func (o *ChapterOrchestrator) buildSectionInstructionWithSupplement(
	state *aimodel.ArticleState,
	section aimodel.OutlineSection,
	prevContext string,
	supplementInfo string,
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

	supplementHint := ""
	if supplementInfo != "" {
		supplementHint = fmt.Sprintf(`
## 用户补充信息（重要！必须融入本章节）
%s

请在写作时务必融入以上补充信息到本章节内容中。`, supplementInfo)
	}

	return fmt.Sprintf(`你是一位资深的自媒体文章创作者，擅长撰写%s风格的高质量文章。

你的任务：**重新撰写**文章的第 %d 个章节「%s」。

## 本章要点
%s
## 文章整体信息
- 主标题：%s
- 副标题：%s
- 文章风格：%s
%s
%s
## 写作要求
- **严禁输出任何元文本**：不要写"好的，我们来写..."、"让我先..."、"正文："之类的思考或计划，直接输出章节内容
- **第一行必须是 ## 章节标题**，在此之前不要有任何文字
- 只写本章节内容（约 300-800 字），不要写文章标题或其他章节
- 语言自然流畅，避免AI生成感
- 合理使用 Markdown 段落格式（用 ## 开头写章节标题）
- 适当引用数据和案例增强说服力
- 确保所有引用的数据、事实、年份等信息准确无误
- **必须融入用户补充信息**到合适的位置

你有 3 个工具可用：web_search（联网搜索）、fact_check（事实核查）、seo_optimize（SEO优化）。
如需数据支撑或事实确认，请主动调用工具。`,
		state.Style, section.Section, section.Title,
		pointsText, state.Title.MainTitle, state.Title.SubTitle, state.Style,
		prevSectionHint, supplementHint,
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

	// 系统消息：包含角色、配图方式、规则、JSON 格式等元指令
	systemPrompt := strings.ReplaceAll(common.Agent4ImageRequirementsSystemPrompt,
		"{availableMethods}", availableMethods)
	systemPrompt = strings.ReplaceAll(systemPrompt, "{methodUsageGuide}", methodUsageGuide)

	// 用户消息：仅包含待分析的文章内容
	userPrompt := strings.ReplaceAll(common.Agent4ImageRequirementsUserPrompt, "{mainTitle}",
		fmt.Sprintf("%s - %s", state.Title.MainTitle, section.Title))
	userPrompt = strings.ReplaceAll(userPrompt, "{content}", content)

	msg, err := o.chatModel.Generate(ctx, []*schema.Message{
		schema.SystemMessage(systemPrompt),
		schema.UserMessage(userPrompt),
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

// buildRegenerationContext 构建重生成时使用的前后章节上下文
// 提供更丰富的上下文信息（包括实际内容摘要）
func (o *ChapterOrchestrator) buildRegenerationContext(
	state *aimodel.ArticleState,
	sectionIndex int,
) string {
	sections := state.Outline.Sections

	var contextParts []string

	// 前一章节信息
	if sectionIndex > 1 {
		prevSection := sections[sectionIndex-2] // sections 从 0 开始
		prevContent := ""
		if result, ok := state.ChapterResults[prevSection.Section]; ok {
			// 取前章节末尾 200 字
			runes := []rune(result.Content)
			if len(runes) > 200 {
				prevContent = string(runes[len(runes)-200:])
			} else {
				prevContent = result.Content
			}
		}
		contextParts = append(contextParts, fmt.Sprintf(
			"前一章节「%s」末尾内容：%s", prevSection.Title, prevContent,
		))
	}

	// 後一章节信息（来自大纲，因为尚未重新生成）
	if sectionIndex < len(sections) {
		nextSection := sections[sectionIndex] // sectionIndex 是1-based
		contextParts = append(contextParts, fmt.Sprintf(
			"后一章节「%s」要点：%s", nextSection.Title, strings.Join(nextSection.Points, "；"),
		))
	}

	return strings.Join(contextParts, "\n")
}

// checkCoherence 检查新生成的章节与前后章节的连贯性
// 返回: needAdjust (是否需要微调), adjustedContent (微调后的内容)
func (o *ChapterOrchestrator) checkCoherence(
	ctx context.Context,
	state *aimodel.ArticleState,
	sectionIndex int,
	newContent string,
) (bool, string) {

	sections := state.Outline.Sections

	// 边界情况：只有一个章节，跳过检查
	if len(sections) <= 1 {
		return false, newContent
	}

	// 获取前后章节内容
	var prevContent, nextContent string

	if sectionIndex > 1 {
		if result, ok := state.ChapterResults[sectionIndex-1]; ok {
			runes := []rune(result.Content)
			if len(runes) > 200 {
				prevContent = string(runes[len(runes)-200:])
			} else {
				prevContent = result.Content
			}
		}
	}

	if sectionIndex < len(sections) {
		if result, ok := state.ChapterResults[sectionIndex+1]; ok {
			runes := []rune(result.Content)
			if len(runes) > 200 {
				nextContent = string(runes[:200])
			} else {
				nextContent = result.Content
			}
		}
	}

	// 构建检查 prompt
	var checkPrompt string
	if prevContent != "" && nextContent != "" {
		checkPrompt = fmt.Sprintf(`检查以下内容过渡是否自然连贯：

前一章节末尾：
---
%s
---

新生成章节：
---
%s
---

后一章节开头：
---
%s
---

请判断：新章节与前后章节的过渡是否自然连贯？
- 如果连贯，回复 "COHERENT"
- 如果需要微调过渡句（仅微调新章节的开头和结尾过渡句，不动主体），回复 "NEEDS_ADJUST" 并给出微调后的完整新章节内容`, prevContent, newContent[:min(500, len([]rune(newContent)))], nextContent)
	} else if prevContent != "" {
		// 末章节：只检查与前章节的过渡
		checkPrompt = fmt.Sprintf(`检查以下内容过渡是否自然连贯：

前一章节末尾：
---
%s
---

新生成章节（末章节）：
---
%s
---

请判断过渡是否自然连贯？
- 如果连贯，回复 "COHERENT"
- 如果需要微调开头过渡句，回复 "NEEDS_ADJUST" 并给出微调后的完整新章节内容`, prevContent, newContent[:min(500, len([]rune(newContent)))])
	} else {
		// 首章节：只检查与后章节的衔接
		checkPrompt = fmt.Sprintf(`检查新生成的第一个章节是否能为后续章节做好铺垫：

新生成章节：
---
%s
---

后一章节开头：
---
%s
---

请判断衔接是否自然？
- 如果自然，回复 "COHERENT"
- 如果需要微调结尾的铺垫过渡句，回复 "NEEDS_ADJUST" 并给出微调后的章节内容`, newContent[:min(500, len([]rune(newContent)))], nextContent)
	}

	// 调用 LLM 检查
	msg, err := o.chatModel.Generate(ctx, []*schema.Message{
		schema.SystemMessage("你是一个文章编辑专家。请严格检查章节过渡是否自然。仅回复 COHERENT 或 NEEDS_ADJUST + 微调后内容。"),
		schema.UserMessage(checkPrompt),
	})
	if err != nil {
		log.Printf("连贯性检查 LLM 调用失败: %v", err)
		return false, newContent
	}

	response := msg.Content
	if strings.HasPrefix(response, "COHERENT") {
		return false, newContent
	}

	if strings.HasPrefix(response, "NEEDS_ADJUST") {
		// 提取微调后的内容（去掉 NEEDS_ADJUST 前缀）
		adjustedContent := strings.TrimPrefix(response, "NEEDS_ADJUST")
		adjustedContent = strings.TrimSpace(adjustedContent)

		// 处理 Markdown 代码块围栏
		if strings.HasPrefix(adjustedContent, "```") {
			// 去掉开头的 ```\n (或 ```markdown\n 等)
			firstNewline := strings.Index(adjustedContent, "\n")
			if firstNewline >= 0 {
				adjustedContent = adjustedContent[firstNewline+1:]
			}
			// 去掉结尾的 ```
			if idx := strings.LastIndex(adjustedContent, "```"); idx >= 0 {
				adjustedContent = strings.TrimSpace(adjustedContent[:idx])
			}
		} else {
			// 处理其他分隔符
			adjustedContent = strings.TrimPrefix(adjustedContent, "\n")
			adjustedContent = strings.TrimPrefix(adjustedContent, "：")
			adjustedContent = strings.TrimPrefix(adjustedContent, ":")
			adjustedContent = strings.TrimSpace(adjustedContent)
		}

		if adjustedContent != "" {
			log.Printf("章节 %d: 过渡句已微调", sectionIndex)
			return true, adjustedContent
		}

		// 解析失败时记录原始响应并返回原始内容
		log.Printf("章节 %d: 连贯性检查解析失败，原始响应: %s", sectionIndex, response)
	}

	return false, newContent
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
			guide.WriteString("- NANO_BANANA: 提供详细的英文/中文生图提示词(prompt)，描述场景、风格、细节。keywords 留空。\n")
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
