package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/yupi/ai-passage-creator/internal/common"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
)

// agent2GenerateOutlineStream 智能体2：生成大纲（流式输出，使用 eino Stream）
func (s *ArticleAgentService) agent2GenerateOutlineStream(ctx context.Context, state *aimodel.ArticleState) error {
	startTime := time.Now()
	agentLog := &aimodel.AgentLog{
		TaskID:    state.TaskID,
		AgentName: "agent2_generate_outline",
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

	descriptionSection := ""
	if state.UserDescription != "" {
		descriptionSection = strings.ReplaceAll(common.Agent2DescriptionSection, "{userDescription}", state.UserDescription)
	}

	prompt := strings.ReplaceAll(common.Agent2OutlinePrompt, "{mainTitle}", state.Title.MainTitle)
	prompt = strings.ReplaceAll(prompt, "{subTitle}", state.Title.SubTitle)
	prompt = strings.ReplaceAll(prompt, "{descriptionSection}", descriptionSection)
	prompt = strings.ReplaceAll(prompt, "{referenceMaterialsSection}", common.BuildTextOnlyReferenceSection(state.ReferenceMaterials))
	prompt += s.getStylePrompt(state.Style)
	agentLog.Prompt = &prompt

	// 使用 eino Stream API
	streamReader, err := s.chatModel.Stream(ctx, []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		return err
	}

	var contentBuilder strings.Builder
	var lastChunk *schema.Message
	for {
		chunk, err := streamReader.Recv()
		if err != nil {
			break // io.EOF or error
		}
		text := chunk.Content
		contentBuilder.WriteString(text)
		lastChunk = chunk // 记录最后一个 chunk（包含 Token 用量）

		s.sendMessage(state.TaskID, map[string]interface{}{
			"type":    common.SSEMsgAgent2Streaming,
			"content": text,
		})
	}

	// 采集 Token 用量（最后一个 chunk 通常包含 usage）
	if lastChunk != nil && lastChunk.ResponseMeta != nil && lastChunk.ResponseMeta.Usage != nil {
		state.AddTokenUsage(lastChunk.ResponseMeta.Usage.PromptTokens,
			lastChunk.ResponseMeta.Usage.CompletionTokens,
			lastChunk.ResponseMeta.Usage.TotalTokens)
	}

	content := contentBuilder.String()

	var outline aimodel.OutlineResult
	if err := json.Unmarshal([]byte(content), &outline); err != nil {
		log.Printf("智能体2：大纲解析失败, content=%s", content)
		agentLog.Status = "FAILED"
		errMsg := "parse outline failed: " + err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("parse outline failed: %w", err)
	}

	state.Outline = &outline
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"sectionsCount": len(outline.Sections),
		"message":       fmt.Sprintf("生成 %d 个段落", len(outline.Sections)),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	log.Printf("智能体2：大纲生成成功, sections=%d", len(outline.Sections))
	return nil
}

// mergeImagesIntoContent 图文合成：根据占位符将配图插入正文
func (s *ArticleAgentService) mergeImagesIntoContent(state *aimodel.ArticleState) {
	startTime := time.Now()
	agentLog := &aimodel.AgentLog{
		TaskID:    state.TaskID,
		AgentName: "agent6_merge_content",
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

	content := state.ContentWithPlaceholders
	images := state.Images

	inputDataJSON, _ := json.Marshal(map[string]interface{}{
		"placeholderCount": len(images),
		"imagesCount":      len(images),
	})
	inputDataStr := string(inputDataJSON)
	agentLog.InputData = &inputDataStr

	log.Printf("图文合成：ContentWithPlaceholders长度=%d, 图片数量=%d", len(content), len(images))

	if len(images) == 0 {
		state.FullContent = content
		agentLog.Status = "SUCCESS"
		outputDataJSON, _ := json.Marshal(map[string]interface{}{
			"message": "无配图，直接使用原文",
		})
		outputDataStr := string(outputDataJSON)
		agentLog.OutputData = &outputDataStr
		return
	}

	fullContent := content
	replacedCount := 0
	for i, image := range images {
		placeholderID := image.PlaceholderID
		log.Printf("图文合成：处理图片[%d] placeholderID=%s, url=%s", i, placeholderID, image.URL)

		if placeholderID != "" {
			if strings.Contains(fullContent, placeholderID) {
				imageMarkdown := fmt.Sprintf("![%s](%s)", image.Description, image.URL)
				fullContent = strings.ReplaceAll(fullContent, placeholderID, imageMarkdown)
				replacedCount++
				log.Printf("图文合成：成功替换占位符 %s", placeholderID)
			} else {
				log.Printf("图文合成：警告 - 占位符未找到: %s", placeholderID)
			}
		} else {
			log.Printf("图文合成：警告 - 图片[%d]的placeholderID为空", i)
		}
	}

	state.FullContent = fullContent
	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"replacedCount": replacedCount,
		"message":       fmt.Sprintf("成功替换 %d 个占位符", replacedCount),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr
	log.Printf("图文合成完成, fullContentLength=%d, 成功替换=%d个占位符", len(fullContent), replacedCount)
}
