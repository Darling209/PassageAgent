package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/yupi/ai-passage-creator/internal/common"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// TitleGeneratorAgent 标题生成 Agent
// 根据选题生成 3-5 个爆款标题方案
type TitleGeneratorAgent struct {
	chatModel       model.ToolCallingChatModel
	agentLogService *service.AgentLogService
}

// NewTitleGeneratorAgent 创建标题生成 Agent
func NewTitleGeneratorAgent(chatModel model.ToolCallingChatModel, agentLogService *service.AgentLogService) *TitleGeneratorAgent {
	return &TitleGeneratorAgent{
		chatModel:       chatModel,
		agentLogService: agentLogService,
	}
}

// Execute 执行标题生成任务（使用 eino Generate）
func (a *TitleGeneratorAgent) Execute(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("TitleGeneratorAgent 开始执行: topic=%s, style=%s", state.Topic, state.Style)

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
		a.agentLogService.SaveLogAsync(agentLog)
	}()

	prompt := strings.ReplaceAll(common.Agent1TitlePrompt, "{topic}", state.Topic)
	prompt = strings.ReplaceAll(prompt, "{referenceMaterialsSection}", common.BuildTextOnlyReferenceSection(state.ReferenceMaterials))
	prompt = strings.ReplaceAll(prompt, "{memoryContext}", state.MemoryInjection) // [NEW] 记忆注入
	prompt += a.getStylePrompt(state.Style)
	agentLog.Prompt = &prompt

	log.Printf("TitleGeneratorAgent：发送请求到 LLM, promptLength=%d", len(prompt))

	msg, err := a.chatModel.Generate(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		log.Printf("TitleGeneratorAgent：LLM 调用失败, error=%v", err)
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("LLM call failed: %w", err)
	}

	content := msg.Content
	log.Printf("TitleGeneratorAgent：收到响应, contentLength=%d", len(content))

	var titleOptions []aimodel.TitleOption
	if err := json.Unmarshal([]byte(content), &titleOptions); err != nil {
		log.Printf("TitleGeneratorAgent：标题方案解析失败, content=%s", content)
		agentLog.Status = "FAILED"
		errMsg := "parse title options: " + err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("parse title options: %w", err)
	}

	state.TitleOptions = titleOptions
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"optionsCount": len(titleOptions),
		"message":      fmt.Sprintf("生成 %d 个标题方案", len(titleOptions)),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	log.Printf("TitleGeneratorAgent：标题方案生成成功, optionsCount=%d", len(titleOptions))
	return nil
}

// getStylePrompt 根据风格获取对应的 Prompt 附加内容
func (a *TitleGeneratorAgent) getStylePrompt(style string) string {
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
