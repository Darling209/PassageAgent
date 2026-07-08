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

// ImageAnalyzerAgent 配图需求分析 Agent
// 分析文章内容，生成配图需求列表并在正文中插入占位符
type ImageAnalyzerAgent struct {
	chatModel       model.ToolCallingChatModel
	agentLogService *service.AgentLogService
}

// NewImageAnalyzerAgent 创建配图需求分析 Agent
func NewImageAnalyzerAgent(chatModel model.ToolCallingChatModel, agentLogService *service.AgentLogService) *ImageAnalyzerAgent {
	return &ImageAnalyzerAgent{
		chatModel:       chatModel,
		agentLogService: agentLogService,
	}
}

// Execute 执行配图需求分析任务（使用 eino Generate）
func (a *ImageAnalyzerAgent) Execute(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("ImageAnalyzerAgent 开始执行: mainTitle=%s, enabledMethods=%v",
		state.Title.MainTitle, state.EnabledImageMethods)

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
		a.agentLogService.SaveLogAsync(agentLog)
	}()

	availableMethods := a.buildAvailableMethodsDescription(state.EnabledImageMethods)
	methodUsageGuide := a.buildMethodUsageGuide(state.EnabledImageMethods)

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

	msg, err := a.chatModel.Generate(ctx, []*schema.Message{
		schema.SystemMessage(systemPrompt),
		schema.UserMessage(userPrompt),
	})
	if err != nil {
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		return err
	}

	content := msg.Content

	// 解析包含占位符的结果
	var result struct {
		ContentWithPlaceholders string                       `json:"contentWithPlaceholders"`
		ImageRequirements       []aimodel.ImageRequirement `json:"imageRequirements"`
	}
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		log.Printf("ImageAnalyzerAgent：配图需求解析失败, content=%s", content)
		agentLog.Status = "FAILED"
		errMsg := "parse image requirements failed: " + err.Error()
		agentLog.ErrorMessage = &errMsg
		return fmt.Errorf("parse image requirements failed: %w", err)
	}

	state.ContentWithPlaceholders = result.ContentWithPlaceholders

	validatedRequirements := a.validateAndFilterImageRequirements(result.ImageRequirements, state.EnabledImageMethods)
	state.ImageRequirements = validatedRequirements

	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"requirementsCount": len(validatedRequirements),
		"message":           fmt.Sprintf("分析出 %d 个配图需求", len(validatedRequirements)),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr

	log.Printf("ImageAnalyzerAgent：配图需求分析成功, count=%d, validated=%d",
		len(result.ImageRequirements), len(validatedRequirements))

	return nil
}

// buildAvailableMethodsDescription 构建可用配图方式说明
func (a *ImageAnalyzerAgent) buildAvailableMethodsDescription(enabledMethods []string) string {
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
func (a *ImageAnalyzerAgent) buildMethodUsageGuide(enabledMethods []string) string {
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

// validateAndFilterImageRequirements 验证并过滤配图需求
func (a *ImageAnalyzerAgent) validateAndFilterImageRequirements(requirements []aimodel.ImageRequirement, enabledMethods []string) []aimodel.ImageRequirement {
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
			log.Printf("配图需求验证通过, position=%d, imageSource=%s", req.Position, imageSource)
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
