package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	agentContext "github.com/yupi/ai-passage-creator/internal/agent/context"
	"github.com/yupi/ai-passage-creator/internal/common"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
)

// OutlineGeneratorAgent 大纲生成 Agent
// 根据标题生成文章大纲（支持流式输出）
type OutlineGeneratorAgent struct {
	chatModel model.ToolCallingChatModel
}

// NewOutlineGeneratorAgent 创建大纲生成 Agent
func NewOutlineGeneratorAgent(chatModel model.ToolCallingChatModel) *OutlineGeneratorAgent {
	return &OutlineGeneratorAgent{
		chatModel: chatModel,
	}
}

// Execute 执行大纲生成任务（流式输出，使用 eino Stream）
func (a *OutlineGeneratorAgent) Execute(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("OutlineGeneratorAgent 开始执行: mainTitle=%s, subTitle=%s",
		state.Title.MainTitle, state.Title.SubTitle)

	descriptionSection := ""
	if state.UserDescription != "" {
		descriptionSection = strings.ReplaceAll(
			common.Agent2DescriptionSection,
			"{userDescription}",
			state.UserDescription,
		)
	}

	prompt := strings.ReplaceAll(common.Agent2OutlinePrompt, "{mainTitle}", state.Title.MainTitle)
	prompt = strings.ReplaceAll(prompt, "{subTitle}", state.Title.SubTitle)
	prompt = strings.ReplaceAll(prompt, "{descriptionSection}", descriptionSection)
	prompt = strings.ReplaceAll(prompt, "{referenceMaterialsSection}", common.BuildTextOnlyReferenceSection(state.ReferenceMaterials))
	prompt = strings.ReplaceAll(prompt, "{memoryContext}", state.MemoryInjection) // [NEW] 记忆注入
	prompt += a.getStylePrompt(state.Style)

	streamHandler := agentContext.GetStreamHandler(ctx)

	content, err := a.callLLMWithStreaming(ctx, prompt, streamHandler)
	if err != nil {
		return err
	}

	var outlineResult aimodel.OutlineResult
	if err := json.Unmarshal([]byte(content), &outlineResult); err != nil {
		log.Printf("OutlineGeneratorAgent：大纲解析失败, content=%s", content)
		return fmt.Errorf("parse outline failed: %w", err)
	}

	state.Outline = &outlineResult
	log.Printf("OutlineGeneratorAgent：大纲生成成功, sections=%d", len(outlineResult.Sections))
	return nil
}

// callLLMWithStreaming 调用 LLM（流式输出，使用 eino Stream）
func (a *OutlineGeneratorAgent) callLLMWithStreaming(ctx context.Context, prompt string, streamHandler agentContext.StreamHandler) (string, error) {
	streamReader, err := a.chatModel.Stream(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		log.Printf("OutlineGeneratorAgent：流式调用失败, error=%v", err)
		return "", fmt.Errorf("streaming LLM call failed: %w", err)
	}

	var contentBuilder strings.Builder
	for {
		chunk, err := streamReader.Recv()
		if err != nil {
			break // io.EOF or error
		}
		text := chunk.Content
		contentBuilder.WriteString(text)

		if streamHandler != nil {
			message := fmt.Sprintf("%s%s", common.SSEMsgAgent2Streaming+":", text)
			streamHandler(message)
		}
	}

	return contentBuilder.String(), nil
}

// getStylePrompt 根据风格获取对应的 Prompt 附加内容
func (a *OutlineGeneratorAgent) getStylePrompt(style string) string {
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
