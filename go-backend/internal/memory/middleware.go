package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	aimodel "github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// MemoryMiddleware 实现 adk.TypedChatModelAgentMiddleware
// 在 Agent 生命周期关键节点注入和采集记忆
type MemoryMiddleware struct {
	adk.TypedBaseChatModelAgentMiddleware[*schema.Message]

	memoryService *service.MemoryService
	chatModel     einomodel.ToolCallingChatModel // 用于语义归档（LLM 提取）
	phaseConfig   PhaseMemoryConfig
}

// PhaseMemoryConfig 各阶段的记忆注入策略
type PhaseMemoryConfig struct {
	InjectSemantic  bool
	InjectEpisodic  bool
	InjectWorking   bool
	MaxEpisodic     int
	MaxConversation int
	RecordEpisode   bool // 是否在 AfterAgent 中归档情景记忆
}

// NewMemoryMiddleware 创建记忆中间件
func NewMemoryMiddleware(
	memoryService *service.MemoryService,
	chatModel einomodel.ToolCallingChatModel,
	phaseCfg PhaseMemoryConfig,
) *MemoryMiddleware {
	return &MemoryMiddleware{
		TypedBaseChatModelAgentMiddleware: adk.TypedBaseChatModelAgentMiddleware[*schema.Message]{},
		memoryService:                     memoryService,
		chatModel:                         chatModel,
		phaseConfig:                       phaseCfg,
	}
}

// BeforeModelRewriteState 在每次 LLM 调用前注入记忆
// 这是记忆注入的核心钩子：可以修改 state.Messages 来注入记忆上下文
func (m *MemoryMiddleware) BeforeModelRewriteState(
	ctx context.Context,
	state *adk.TypedChatModelAgentState[*schema.Message],
	mc *adk.TypedModelContext[*schema.Message],
) (context.Context, *adk.TypedChatModelAgentState[*schema.Message], error) {

	// 1. 从 Session Values 获取上下文信息
	sv := adk.GetSessionValues(ctx)
	userID, _ := sv["user_id"].(int64)
	taskID, _ := sv["task_id"].(string)
	phase, _ := sv["phase"].(string)

	if userID == 0 {
		return ctx, state, nil // 无用户信息，跳过记忆注入
	}

	// 2. 构建记忆上下文文本
	memoryText := m.buildMemoryText(ctx, userID, taskID, phase)

	if memoryText == "" {
		return ctx, state, nil
	}

	// 3. 注入记忆到消息列表：在系统消息和用户消息之间插入
	augmentedMessages := m.injectMemoryIntoMessages(state.Messages, memoryText)

	// 4. 返回修改后的 state
	state.Messages = augmentedMessages

	log.Printf("MemoryMiddleware: 已注入记忆到 LLM 调用, phase=%s, memoryLen=%d, msgCount=%d",
		phase, len(memoryText), len(augmentedMessages))

	return ctx, state, nil
}

// AfterAgent 在 Agent 运行结束后归档记忆
func (m *MemoryMiddleware) AfterAgent(
	ctx context.Context,
	state *adk.TypedChatModelAgentState[*schema.Message],
) (context.Context, error) {

	if !m.phaseConfig.RecordEpisode {
		return ctx, nil
	}

	sv := adk.GetSessionValues(ctx)
	userID, _ := sv["user_id"].(int64)
	taskID, _ := sv["task_id"].(string)

	if userID == 0 {
		return ctx, nil
	}

	// 异步归档情景记忆
	go m.archiveEpisode(userID, taskID, state)

	return ctx, nil
}

// ===== 内部方法 =====

// buildMemoryText 构建记忆上下文文本
func (m *MemoryMiddleware) buildMemoryText(ctx context.Context, userID int64, taskID, phase string) string {
	var sections []string

	// 1. 语义记忆（用户写作画像）
	if m.phaseConfig.InjectSemantic {
		text, err := m.memoryService.GetSemanticContext(ctx, userID)
		if err == nil && text != "" {
			sections = append(sections, text)
		}
	}

	// 2. 情景记忆（历史写作经验）
	if m.phaseConfig.InjectEpisodic {
		episodes, err := m.memoryService.GetRelevantEpisodes(ctx, userID, phase, m.phaseConfig.MaxEpisodic)
		if err == nil && len(episodes) > 0 {
			section := "## 历史写作经验\n"
			for _, ep := range episodes {
				if ep.Summary != nil {
					section += fmt.Sprintf("- %s\n", *ep.Summary)
				}
			}
			sections = append(sections, section)
		}
	}

	// 3. 工作记忆（本任务对话历史）
	if m.phaseConfig.InjectWorking && taskID != "" {
		text := m.memoryService.GetWorkingMemoryContext(ctx, taskID, m.phaseConfig.MaxConversation)
		if text != "" {
			sections = append(sections, text)
		}
	}

	if len(sections) == 0 {
		return ""
	}

	return "## 用户偏好与历史经验\n以下记忆信息请你在写作时参考：\n\n" + joinSections(sections)
}

// injectMemoryIntoMessages 将记忆文本注入到消息列表中
// 在首条 System Message 后插入 User Message 承载记忆
func (m *MemoryMiddleware) injectMemoryIntoMessages(
	messages []*schema.Message,
	memoryText string,
) []*schema.Message {

	var augmented []*schema.Message

	systemInserted := false
	for _, msg := range messages {
		augmented = append(augmented, msg)
		if !systemInserted && msg.Role == schema.System {
			augmented = append(augmented, schema.UserMessage(memoryText))
			systemInserted = true
		}
	}

	// 如果没有系统消息，在开头插入
	if !systemInserted {
		augmented = append([]*schema.Message{
			schema.UserMessage(memoryText),
		}, augmented...)
	}

	return augmented
}

// archiveEpisode 从 Agent 执行结果中提取信息并归档情景记忆
func (m *MemoryMiddleware) archiveEpisode(userID int64, taskID string, state *adk.TypedChatModelAgentState[*schema.Message]) {
	episodeType := m.phaseConfigToEpisodeType()

	// 使用 LLM 做语义提取，提取失败则降级为机械统计
	extraction := m.extractSemanticInfo(state)

	_ = m.memoryService.ArchiveEpisode(context.Background(), aimodel.EpisodeArchiveRequest{
		UserID:       userID,
		TaskID:       taskID,
		EpisodeType:  episodeType,
		Summary:      extraction.Summary,
		KeyDecisions: extraction.KeyDecisions,
		UserFeedback: extraction.UserFeedback,
		Importance:   extraction.Importance,
	})
}

// phaseConfigToEpisodeType 将阶段配置映射为情景记忆类型
func (m *MemoryMiddleware) phaseConfigToEpisodeType() string {
	if m.phaseConfig.InjectWorking {
		return aimodel.EpisodeTypeContent
	}
	if m.phaseConfig.InjectEpisodic {
		return aimodel.EpisodeTypeOutline
	}
	return aimodel.EpisodeTypeTitle
}

// ===== 语义提取 =====

// episodeExtraction 情景记忆语义提取结果
type episodeExtraction struct {
	Summary      string  `json:"summary"`      // 语义摘要：本阶段发生了什么
	KeyDecisions *string `json:"keyDecisions"` // JSON 数组：关键决策点
	UserFeedback *string `json:"userFeedback"` // JSON：用户反馈态度
	Importance   float64 `json:"importance"`   // 重要性评分 0~1
}

// extractSemanticInfo 使用 LLM 从 Agent 执行状态中提取语义化信息
// 如果 chatModel 不可用或 LLM 调用失败，降级为机械统计
func (m *MemoryMiddleware) extractSemanticInfo(state *adk.TypedChatModelAgentState[*schema.Message]) episodeExtraction {
	if m.chatModel == nil {
		return m.fallbackExtraction(state)
	}

	// 构建提取 Prompt
	conversationText := m.formatMessagesForExtraction(state.Messages)
	if strings.TrimSpace(conversationText) == "" {
		return m.fallbackExtraction(state)
	}

	extractionPrompt := buildExtractionPrompt(conversationText)

	// 调用 LLM（带超时控制）
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	resp, err := m.chatModel.Generate(ctx, []*schema.Message{
		schema.SystemMessage(extractionSystemPrompt),
		schema.UserMessage(extractionPrompt),
	})
	if err != nil {
		log.Printf("MemoryMiddleware: LLM 语义提取失败，降级为机械统计: %v", err)
		return m.fallbackExtraction(state)
	}

	// 解析 LLM 返回的 JSON
	var extraction episodeExtraction
	content := cleanJSONResponse(resp.Content)
	if err := json.Unmarshal([]byte(content), &extraction); err != nil {
		log.Printf("MemoryMiddleware: 语义提取 JSON 解析失败，降级为机械统计: content=%s, err=%v",
			truncate(content, 200), err)
		return m.fallbackExtraction(state)
	}

	// 合法性校验
	if extraction.Summary == "" {
		extraction.Summary = m.mechanicalSummary(state)
	}
	if extraction.Importance <= 0 || extraction.Importance > 1 {
		extraction.Importance = 0.5
	}

	log.Printf("MemoryMiddleware: 语义提取成功, summary=%s, importance=%.2f, hasDecisions=%v, hasFeedback=%v",
		truncate(extraction.Summary, 80), extraction.Importance,
		extraction.KeyDecisions != nil, extraction.UserFeedback != nil)

	return extraction
}

// fallbackExtraction 降级方案：机械统计
func (m *MemoryMiddleware) fallbackExtraction(state *adk.TypedChatModelAgentState[*schema.Message]) episodeExtraction {
	return episodeExtraction{
		Summary:    m.mechanicalSummary(state),
		Importance: 0.5,
	}
}

// mechanicalSummary 机械统计摘要（降级使用）
func (m *MemoryMiddleware) mechanicalSummary(state *adk.TypedChatModelAgentState[*schema.Message]) string {
	msgCount := len(state.Messages)
	totalLen := 0
	for _, msg := range state.Messages {
		totalLen += len(msg.Content)
	}
	return fmt.Sprintf("本轮对话共 %d 条消息，总长度 %d 字符", msgCount, totalLen)
}

// formatMessagesForExtraction 将 Agent 消息列表格式化为 LLM 可读的对话文本
func (m *MemoryMiddleware) formatMessagesForExtraction(messages []*schema.Message) string {
	if len(messages) == 0 {
		return ""
	}

	var parts []string
	for _, msg := range messages {
		roleLabel := roleToLabel(msg.Role)
		content := truncate(msg.Content, 2000) // 每条消息截断过长内容
		if strings.TrimSpace(content) == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("[%s]: %s", roleLabel, content))
	}

	return strings.Join(parts, "\n\n")
}

// ===== PhasePresets 预设的各阶段记忆配置 =====

var PhasePresets = map[string]PhaseMemoryConfig{
	"PHASE1_TITLE": {
		InjectSemantic: true,
		InjectEpisodic: true,
		InjectWorking:  false,
		MaxEpisodic:    2,
		RecordEpisode:  true,
	},
	"PHASE2_OUTLINE": {
		InjectSemantic: true,
		InjectEpisodic: true,
		InjectWorking:  false,
		MaxEpisodic:    3,
		RecordEpisode:  true,
	},
	"PHASE3_CONTENT": {
		InjectSemantic:  true,
		InjectEpisodic:  true,
		InjectWorking:   true,
		MaxEpisodic:     3,
		MaxConversation: 5,
		RecordEpisode:   true,
	},
	"OUTLINE_EDIT": {
		InjectSemantic:  true,
		InjectEpisodic:  false,
		InjectWorking:   true,
		MaxConversation: 10,
		RecordEpisode:   false,
	},
}

// EpisodeTypeMapping 阶段 → 情景记忆类型映射
var EpisodeTypeMapping = map[string]string{
	"PHASE1_TITLE":   aimodel.EpisodeTypeTitle,
	"PHASE2_OUTLINE": aimodel.EpisodeTypeOutline,
	"PHASE3_CONTENT": aimodel.EpisodeTypeContent,
	"OUTLINE_EDIT":   aimodel.EpisodeTypeOutlineEdit,
}

// ===== 工具函数 =====

// extractionSystemPrompt 语义提取的系统指令
const extractionSystemPrompt = `你是一个信息提取助手。你的任务是从 AI Agent 的对话记录中提取结构化信息。

请严格返回 JSON 格式，不要包含任何其他内容。

字段说明：
- summary: 1-2 句话概括本阶段发生了什么（用户做了什么选择、AI 生成了什么、结果如何）
- keyDecisions: 关键决策点列表（如"用户选择了科技资讯风格"、"标题定为《AI改变未来》"），如果没有明确的决策点则为 null
- userFeedback: 用户对 AI 生成结果的反馈态度，值为 "positive"（满意/认可）、"negative"（不满意/要求重做）、"neutral"（无明确态度），如果无法判断则为 null
- importance: 0~1 的重要性评分
  * 0.7-0.9: 用户明确表达了满意/不满意（给出了具体的正面/负面反馈）
  * 0.5-0.6: 用户做了明确的选择或决策
  * 0.3-0.4: 用户只是确认或跳过，无明显反馈

示例输出：
{"summary":"用户选择了方案2的标题《AI改变未来》，对标题风格表示认可","keyDecisions":["选择标题方案2","确认科技资讯风格"],"userFeedback":"positive","importance":0.75}`

// buildExtractionPrompt 构建提取 Prompt
func buildExtractionPrompt(conversationText string) string {
	return fmt.Sprintf(`请从以下 AI Agent 对话记录中提取结构化信息：

---
%s
---

请分析对话内容，提取：
1. 用户在本阶段做了什么选择或决策？
2. 用户对 AI 生成的结果有什么反馈（正面/负面/无）？
3. 本阶段的重要性如何（根据用户的参与度和反馈强度）？

直接返回 JSON：`, conversationText)
}

func joinSections(sections []string) string {
	result := ""
	for i, s := range sections {
		if i > 0 {
			result += "\n---\n"
		}
		result += s
	}
	return result
}

// BuildInjectionText 为简单 Agent（Prompt 级注入）构建记忆文本
// 供 Service 层在 Prompt 组装阶段调用
func BuildInjectionText(ctx context.Context, memoryService *service.MemoryService, userID int64, taskID, phase string, cfg PhaseMemoryConfig) string {
	if memoryService == nil || userID == 0 {
		return ""
	}

	var sections []string

	if cfg.InjectSemantic {
		text, err := memoryService.GetSemanticContext(ctx, userID)
		if err == nil && text != "" {
			sections = append(sections, text)
		}
	}

	if cfg.InjectEpisodic {
		episodes, err := memoryService.GetRelevantEpisodes(ctx, userID, phase, cfg.MaxEpisodic)
		if err == nil && len(episodes) > 0 {
			section := "## 历史写作经验\n"
			for _, ep := range episodes {
				if ep.Summary != nil {
					section += fmt.Sprintf("- %s\n", *ep.Summary)
				}
			}
			sections = append(sections, section)
		}
	}

	if cfg.InjectWorking && taskID != "" {
		text := memoryService.GetWorkingMemoryContext(ctx, taskID, cfg.MaxConversation)
		if text != "" {
			sections = append(sections, text)
		}
	}

	if len(sections) == 0 {
		return ""
	}

	return "## 用户偏好与历史经验\n以下记忆信息请你在写作时参考：\n\n" + joinSections(sections)
}

// roleToLabel 将 schema.RoleType 转为中文标签
func roleToLabel(role schema.RoleType) string {
	switch role {
	case schema.User:
		return "用户"
	case schema.Assistant:
		return "AI助手"
	case schema.System:
		return "系统指令"
	case schema.Tool:
		return "工具结果"
	default:
		return string(role)
	}
}

// cleanJSONResponse 清理 LLM 返回的 JSON（去除 markdown 代码块包裹）
func cleanJSONResponse(content string) string {
	content = strings.TrimSpace(content)
	// 去除 ```json ... ``` 包裹
	if strings.HasPrefix(content, "```") {
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)
	}
	return content
}

// truncate 截断字符串
func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// Ensure time is used (for archiveEpisode context)
var _ = time.Now
