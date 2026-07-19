package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/yupi/ai-passage-creator/internal/agent/tools"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/memory"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// ContentAgentWithTool 带 3 个 Tool 的正文生成 Agent
// 使用 eino ADK ChatModelAgent（ReAct 模式），LLM 自主决定何时调用搜索/核查/优化
type ContentAgentWithTool struct {
	chatModel       model.ToolCallingChatModel
	webSearchTool   *tools.WebSearchTool
	factCheckTool   *tools.FactCheckTool
	seoTool         *tools.SEOTool
	agentLogService *service.AgentLogService
	sseManager      *common.SSEManager
	memoryService   *service.MemoryService // [NEW]
}

// NewContentAgentWithTool 创建带 Tool 的正文生成 Agent
func NewContentAgentWithTool(
	chatModel model.ToolCallingChatModel,
	webSearchTool *tools.WebSearchTool,
	factCheckTool *tools.FactCheckTool,
	seoTool *tools.SEOTool,
	agentLogService *service.AgentLogService,
	sseManager *common.SSEManager,
	memoryService *service.MemoryService, // [NEW]
) *ContentAgentWithTool {
	return &ContentAgentWithTool{
		chatModel:       chatModel,
		webSearchTool:   webSearchTool,
		factCheckTool:   factCheckTool,
		seoTool:         seoTool,
		agentLogService: agentLogService,
		sseManager:      sseManager,
		memoryService:   memoryService,
	}
}

// Execute 执行正文生成任务（eino ADK ChatModelAgent ReAct + 3 Tools）
func (a *ContentAgentWithTool) Execute(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("ContentAgentWithTool 开始执行: mainTitle=%s, hasImages=%v, refCount=%d",
		state.Title.MainTitle, state.HasImageReferences, len(state.ReferenceMaterials))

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
		a.agentLogService.SaveLogAsync(agentLog)
	}()

	// 设置所有 tool 的任务 ID（用于 SSE 通知）
	a.webSearchTool.SetTaskID(state.TaskID)
	a.factCheckTool.SetTaskID(state.TaskID)
	a.seoTool.SetTaskID(state.TaskID)

	// 构建系统指令 + 用户消息
	instruction := a.buildInstruction(state)
	userMessage := a.buildUserMessage(state)

	prompt := userMessage
	agentLog.Prompt = &prompt

	// 构建消息列表（支持多模态）
	msgs := a.buildMessages(state, instruction, userMessage)

	// 当有图片参考时，由于 eino ADK 的 ChatModelAgent 可能不完全支持
	// UserInputMultiContent，直接使用底层 Generate
	if state.HasImageReferences && len(state.ReferenceMaterials) > 0 {
		return a.executeMultimodal(ctx, state, msgs, agentLog)
	}

	// 创建 eino ADK ChatModelAgent（ReAct 模式，注册 3 个 Tool）
	// [NEW] 构建中间件列表
	var middlewares []adk.TypedChatModelAgentMiddleware[*schema.Message]
	if a.memoryService != nil {
		phaseCfg := memory.PhasePresets["PHASE3_CONTENT"]
		memMiddleware := memory.NewMemoryMiddleware(a.memoryService, a.chatModel, phaseCfg)
		middlewares = append(middlewares, memMiddleware)
	}

	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Model:       a.chatModel,
		Instruction: instruction,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{
					a.webSearchTool,
					a.factCheckTool,
					a.seoTool,
				},
			},
		},
		MaxIterations: 5,
		Handlers:     middlewares, // [NEW]
	})
	if err != nil {
		agentLog.Status = "FAILED"
		errMsg := fmt.Sprintf("创建 ChatModelAgent 失败: %v", err)
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("create ChatModelAgent failed: %w", err)
	}

	// 创建 Runner 并执行（开启流式输出）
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
			log.Printf("ContentAgentWithTool: Agent 事件错误: %v", event.Err)
			continue
		}

		// 处理输出消息
		if event.Output != nil && event.Output.MessageOutput != nil {
			msgVariant := event.Output.MessageOutput

			// 检测 Tool 调用结果（通过 Role 判断）
			if msgVariant.Role == schema.Tool {
				toolName := msgVariant.ToolName
				log.Printf("ContentAgentWithTool: 工具 %s 执行完成", toolName)

				// 记录工具调用
				state.AddToolCall("agent3_generate_content", toolName)

				// 推送工具调用通知
				var sseType string
				var sseMsg string
				switch toolName {
				case "web_search":
					sseType = common.SSEMsgSearchToolCall
					sseMsg = "AI 已完成联网搜索"
				case "fact_check":
					sseType = common.SSEMsgFactCheckCall
					sseMsg = "AI 已完成事实核查"
				case "seo_optimize":
					sseType = common.SSEMsgSEOCall
					sseMsg = "AI 已完成 SEO 优化"
				}

				if sseType != "" && a.sseManager != nil {
					a.sseManager.Send(state.TaskID, map[string]interface{}{
						"type":    sseType,
						"message": sseMsg,
						"tool":    toolName,
					})
				}
				continue
			}

			// 处理 LLM 流式输出
			if msgVariant.IsStreaming && msgVariant.MessageStream != nil {
				// 从流中读取文本块
				var lastStreamChunk *schema.Message
				for {
					chunk, err := msgVariant.MessageStream.Recv()
					if err != nil {
						break
					}
					text := chunk.Content
					fullContent.WriteString(text)
					lastStreamChunk = chunk

					// 推送流式内容
					if a.sseManager != nil {
						a.sseManager.Send(state.TaskID, map[string]interface{}{
							"type":    common.SSEMsgAgent3Streaming,
							"content": text,
						})
					}
				}
				// 采集流式 Token 用量（最后一个 chunk）
				if lastStreamChunk != nil && lastStreamChunk.ResponseMeta != nil && lastStreamChunk.ResponseMeta.Usage != nil {
					state.AddTokenUsage(lastStreamChunk.ResponseMeta.Usage.PromptTokens,
						lastStreamChunk.ResponseMeta.Usage.CompletionTokens,
						lastStreamChunk.ResponseMeta.Usage.TotalTokens)
				}
			} else if msgVariant.Message != nil {
				// 非流式消息
				text := msgVariant.Message.Content
				if text != "" {
					fullContent.WriteString(text)

					if a.sseManager != nil {
						a.sseManager.Send(state.TaskID, map[string]interface{}{
							"type":    common.SSEMsgAgent3Streaming,
							"content": text,
						})
					}
				}
				// 采集 Token 用量（非流式消息中可能包含 usage）
				if msgVariant.Message.ResponseMeta != nil && msgVariant.Message.ResponseMeta.Usage != nil {
					state.AddTokenUsage(msgVariant.Message.ResponseMeta.Usage.PromptTokens,
						msgVariant.Message.ResponseMeta.Usage.CompletionTokens,
						msgVariant.Message.ResponseMeta.Usage.TotalTokens)
				}
			}
		}
	}

	state.Content = fullContent.String()
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"contentLength": len(state.Content),
		"message":       fmt.Sprintf("正文长度: %d 字符", len(state.Content)),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	log.Printf("ContentAgentWithTool：正文生成成功, length=%d", len(state.Content))
	return nil
}

// buildInstruction 构建系统指令
func (a *ContentAgentWithTool) buildInstruction(state *aimodel.ArticleState) string {
	return fmt.Sprintf(`你是一位资深的自媒体文章创作者，擅长撰写%s风格的高质量文章。

你的任务：根据大纲撰写一篇完整的文章。你有以下三个工具可以使用。

## 写作要求
- 语言自然流畅，避免AI生成感
- 每个章节段落清晰，合理使用Markdown标题和列表
- 适当引用数据和案例增强说服力
- 确保所有引用的数据、事实、年份等信息准确无误
- 文章结构清晰，关键词布局合理，利于搜索引擎收录

## 工具1: web_search — 联网搜索
**应该搜索的情况：**
- 文章涉及具体数据、统计信息、年份等需要核实的内容
- 大纲中有你不确定的技术概念或术语
- 需要引用最新案例或趋势来支撑观点
**不应该搜索的情况：**
- 常识性知识和基础概念
- 纯个人观点和主观判断

## 工具2: fact_check — 事实核查
**工作流程：写完一个段落后，如果包含关键数据或事实，应主动调用核查**
**应该核查的情况：**
- 段落中引用了具体数字、百分比、金额等数据
- 提到了特定年份的历史事件或时间节点
- 涉及专业术语定义、技术原理
- 引用了人物言论或公司信息
**不应该核查的情况：**
- 纯个人观点段落
- 没有具体数据的泛泛描述
核查结果请认真对待，如有事实错误请立即修正后再继续写作。

## 工具3: seo_optimize — SEO 优化
**工作流程：写完一个章节并核查无误后，对标题和关键段落进行 SEO 优化**
**应该优化的情况：**
- 每个章节的 H2/H3 标题
- 文章开头的引入段落（meta description 来源）
- 包含目标关键词的核心段落
**不需要优化的情况：**
- 过渡性段落
- 纯叙述性内容
每次优化后，根据建议调整文章内容，提升搜索引擎可见性。

## 推荐工作流程
1. 写一个章节的正文 → 2. 对关键数据调用 fact_check → 3. 修正事实错误 → 4. 调用 seo_optimize 优化 → 5. 继续写下一个章节`, state.Style)
}

// buildUserMessage 构建用户消息
func (a *ContentAgentWithTool) buildUserMessage(state *aimodel.ArticleState) string {
	outlineJSON, _ := json.Marshal(state.Outline.Sections)
	base := fmt.Sprintf(`请根据以下大纲撰写文章：

主标题：%s
副标题：%s
大纲：%s`,
		state.Title.MainTitle,
		state.Title.SubTitle,
		string(outlineJSON),
	)

	// 注入参考素材全文
	refSection := common.BuildFullReferenceSection(state.ReferenceMaterials)
	if refSection != "" {
		base += refSection
	}

	// 注入图片参考说明
	imageDesc := common.BuildReferenceImagesDesc(state.ReferenceMaterials)
	if imageDesc != "" {
		base += imageDesc
	}

	base += `

请按照推荐工作流程开始撰写：先写一个章节，核查事实，优化 SEO，然后继续下一个章节。`

	return base
}

// buildMessages 构建消息列表（支持多模态）
func (a *ContentAgentWithTool) buildMessages(state *aimodel.ArticleState, instruction, userPrompt string) []*schema.Message {
	var msgs []*schema.Message

	// System 消息始终是纯文本
	if instruction != "" {
		msgs = append(msgs, schema.SystemMessage(instruction))
	}

	// User 消息：根据是否有图片参考决定格式
	if state.HasImageReferences {
		imageURLs := common.CollectImageURLs(state.ReferenceMaterials)
		if len(imageURLs) > 0 {
			msgs = append(msgs, buildMultimodalUserMessage(userPrompt, imageURLs))
			return msgs
		}
	}

	// 纯文本消息（保持原有方式）
	msgs = append(msgs, schema.UserMessage(userPrompt))
	return msgs
}

// executeMultimodal 多模态模式：直接使用 Generate（不使用 ReAct Tools 循环）
// 当有图片参考时，先完成正文生成，后续通过 SEO 合并优化
func (a *ContentAgentWithTool) executeMultimodal(
	ctx context.Context,
	state *aimodel.ArticleState,
	msgs []*schema.Message,
	agentLog *aimodel.AgentLog,
) error {
	log.Printf("ContentAgentWithTool: 进入多模态模式（跳过 ADK ReAct，使用直接 Generate）")

	startTime := time.Now()

	// 记录完整 prompt
	promptBytes, _ := json.Marshal(msgs)
	promptStr := string(promptBytes)
	agentLog.Prompt = &promptStr

	// 使用流式 Generate
	streamReader, err := a.chatModel.Stream(ctx, msgs)
	if err != nil {
		agentLog.Status = "FAILED"
		errMsg := fmt.Sprintf("多模态 Stream 调用失败: %v", err)
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("multimodal stream failed: %w", err)
	}

	var contentBuilder strings.Builder
	var lastChunk *schema.Message
	for {
		chunk, err := streamReader.Recv()
		if err != nil {
			break
		}
		text := chunk.Content
		contentBuilder.WriteString(text)
		lastChunk = chunk

		if a.sseManager != nil {
			a.sseManager.Send(state.TaskID, map[string]interface{}{
				"type":    common.SSEMsgAgent3Streaming,
				"content": text,
			})
		}
	}

	// 采集 Token 用量
	if lastChunk != nil && lastChunk.ResponseMeta != nil && lastChunk.ResponseMeta.Usage != nil {
		state.AddTokenUsage(lastChunk.ResponseMeta.Usage.PromptTokens,
			lastChunk.ResponseMeta.Usage.CompletionTokens,
			lastChunk.ResponseMeta.Usage.TotalTokens)
	}

	state.Content = contentBuilder.String()
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"contentLength": len(state.Content),
		"message":       fmt.Sprintf("多模态模式：正文长度 %d 字符", len(state.Content)),
		"durationMs":    int(time.Since(startTime).Milliseconds()),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	log.Printf("ContentAgentWithTool：多模态正文生成成功, length=%d", len(state.Content))
	return nil
}

// buildMultimodalUserMessage 构建"文本 + 多张图片"的用户消息
func buildMultimodalUserMessage(textPrompt string, imageURLs []string) *schema.Message {
	var parts []schema.MessageInputPart

	parts = append(parts, schema.MessageInputPart{
		Type: schema.ChatMessagePartTypeText,
		Text: textPrompt,
	})

	for _, url := range imageURLs {
		u := url
		parts = append(parts, schema.MessageInputPart{
			Type: schema.ChatMessagePartTypeImageURL,
			Image: &schema.MessageInputImage{
				MessagePartCommon: schema.MessagePartCommon{
					URL: &u,
				},
				Detail: schema.ImageURLDetailHigh,
			},
		})
	}

	return &schema.Message{
		Role:                  schema.User,
		UserInputMultiContent: parts,
	}
}
