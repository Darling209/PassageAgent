package service

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/cloudwego/eino/schema"
	eino_openai "github.com/cloudwego/eino-ext/components/model/openai"

	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/model"
)

// SVGDiagramService SVG 概念示意图生成服务
// 调用 LLM 生成 SVG 代码
type SVGDiagramService struct {
	config   config.SVGDiagramConfig
	aiConfig config.AIConfig
}

// NewSVGDiagramService 创建 SVG 示意图服务
func NewSVGDiagramService(cfg config.SVGDiagramConfig, aiCfg config.AIConfig) *SVGDiagramService {
	return &SVGDiagramService{
		config:   cfg,
		aiConfig: aiCfg,
	}
}

// GetMethod 返回方法名
func (s *SVGDiagramService) GetMethod() string {
	return common.ImageMethodSVGDiagram
}

// IsAvailable 是否可用
func (s *SVGDiagramService) IsAvailable() bool {
	return s.config.Enabled && s.aiConfig.DashScope.APIKey != ""
}

// SearchImage SVGDiagram 是生成类服务，不实现此方法
func (s *SVGDiagramService) SearchImage(keywords string) (string, error) {
	return "", fmt.Errorf("SVGDiagram 是生成类服务，请使用 GetImageData")
}

// GetImageData 生成 SVG 示意图数据
func (s *SVGDiagramService) GetImageData(req *model.ImageRequest) (*model.ImageData, error) {
	requirement := req.GetEffectiveParam(true)
	return s.GenerateSVGDiagramData(requirement)
}

// GenerateSVGDiagramData 生成 SVG 概念示意图数据
func (s *SVGDiagramService) GenerateSVGDiagramData(requirement string) (*model.ImageData, error) {
	if strings.TrimSpace(requirement) == "" {
		log.Println("SVG 图表需求为空")
		return nil, fmt.Errorf("需求为空")
	}

	// 1. 调用 LLM 生成 SVG 代码
	svgCode, err := s.callLLMToGenerateSVG(requirement)
	if err != nil || strings.TrimSpace(svgCode) == "" {
		return nil, fmt.Errorf("LLM 未生成 SVG 代码: %w", err)
	}

	// 2. 验证 SVG 格式
	if !s.isValidSVG(svgCode) {
		return nil, fmt.Errorf("生成的 SVG 代码格式无效")
	}

	// 3. 转换为字节数据
	svgBytes := []byte(svgCode)

	log.Printf("SVG 概念示意图生成成功, size=%d bytes", len(svgBytes))
	return model.FromBytes(svgBytes, "image/svg+xml"), nil
}

// callLLMToGenerateSVG 调用 LLM 生成 SVG 代码（使用 eino）
func (s *SVGDiagramService) callLLMToGenerateSVG(requirement string) (string, error) {
	// 创建 eino ChatModel 客户端
	chatModel, err := eino_openai.NewChatModel(context.Background(), &eino_openai.ChatModelConfig{
		BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		APIKey:  s.aiConfig.DashScope.APIKey,
		Model:   s.aiConfig.DashScope.Model,
	})
	if err != nil {
		return "", fmt.Errorf("创建LLM客户端失败: %w", err)
	}

	// 构建提示词
	prompt := strings.ReplaceAll(common.SVGDiagramGenerationPrompt, "{requirement}", requirement)

	// 调用 LLM（使用 eino Generate）
	msg, err := chatModel.Generate(context.Background(), []*schema.Message{
		schema.UserMessage(prompt),
	})
	if err != nil {
		return "", fmt.Errorf("LLM调用失败: %w", err)
	}

	// 提取纯 SVG 代码（去除 LLM 可能包裹的 markdown 代码块或 HTML）
	svgCode := extractPureSVG(msg.Content)
	if svgCode == "" {
		return "", fmt.Errorf("LLM 响应中未提取到有效的 SVG 代码")
	}

	return svgCode, nil
}

// extractPureSVG 从 LLM 响应中提取纯 SVG 代码
// 处理 LLM 常见的包裹方式：markdown 代码块、HTML 文档壳等
func extractPureSVG(raw string) string {
	content := strings.TrimSpace(raw)
	if content == "" {
		return ""
	}

	// 1. 去除 markdown 代码块包裹（```svg ... ``` 或 ```xml ... ``` 或 ``` ... ```）
	// 尝试匹配以 ``` 开头、``` 结尾的模式
	if strings.HasPrefix(content, "```") {
		// 找到第一个换行后的内容开始位置
		codeStart := strings.Index(content, "\n")
		if codeStart == -1 {
			return "" // 没有实际内容
		}
		// 找到最后一个 ``` 之前的位置
		lastFence := strings.LastIndex(content, "```")
		if lastFence <= codeStart {
			return "" // 没有闭合的代码块
		}
		content = strings.TrimSpace(content[codeStart:lastFence])
	}

	// 2. 去除可能的 HTML 文档壳
	// 如果内容包含 <html> 或 <body> 标签，提取其中的 SVG
	lowerContent := strings.ToLower(content)
	svgStart := strings.Index(lowerContent, "<svg")
	svgEnd := strings.LastIndex(lowerContent, "</svg>")
	if svgStart != -1 && svgEnd != -1 && svgEnd > svgStart {
		// 提取从 <svg 到 </svg> 结束（包含闭合标签）
		content = content[svgStart : svgEnd+len("</svg>")]
	}

	// 3. 再次去除可能的残留 markdown 代码块标记
	content = strings.TrimSpace(content)
	if strings.HasPrefix(content, "```") {
		codeStart := strings.Index(content, "\n")
		if codeStart != -1 {
			lastFence := strings.LastIndex(content, "```")
			if lastFence > codeStart {
				content = strings.TrimSpace(content[codeStart:lastFence])
			}
		}
	}

	return content
}

// isValidSVG 验证 SVG 格式
// 必须是纯 SVG/XML 开头，且包含完整的 <svg> 标签
func (s *SVGDiagramService) isValidSVG(svgCode string) bool {
	trimmed := strings.TrimSpace(svgCode)
	lower := strings.ToLower(trimmed)

	// 必须以 <svg 或 <?xml 开头（拒绝 markdown、HTML 等非 SVG 内容）
	if !strings.HasPrefix(lower, "<svg") && !strings.HasPrefix(lower, "<?xml") {
		log.Printf("isValidSVG: 内容不以 <svg 或 <?xml 开头，开头为: %.50s", trimmed)
		return false
	}

	// 必须包含 <svg 和 </svg>
	hasOpen := strings.Contains(lower, "<svg")
	hasClose := strings.Contains(lower, "</svg>")
	if !hasOpen || !hasClose {
		log.Printf("isValidSVG: 缺少 <svg> 标签, hasOpen=%v, hasClose=%v", hasOpen, hasClose)
		return false
	}

	// 不能包含 markdown 代码块标记
	if strings.Contains(trimmed, "```") {
		log.Println("isValidSVG: 内容包含 markdown 代码块标记 ```")
		return false
	}

	return true
}
