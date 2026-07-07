package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// seoInput SEO 优化工具输入参数
type seoInput struct {
	Content        string `json:"content"`
	TargetKeywords string `json:"target_keywords,omitempty"`
	SectionTitle   string `json:"section_title,omitempty"`
}

// SEOTool SEO 优化工具
// 让 LLM 在生成正文后可以自主优化文章的搜索引擎可见性
type SEOTool struct {
	chatModel    model.ToolCallingChatModel
	taskID       string
	sectionIndex int // 章节序号（升级：支持章节级 SSE 通知）
}

// NewSEOTool 创建 SEO 优化工具
func NewSEOTool(chatModel model.ToolCallingChatModel) *SEOTool {
	return &SEOTool{
		chatModel: chatModel,
	}
}

// SetTaskID 设置当前任务 ID
func (t *SEOTool) SetTaskID(taskID string) {
	t.taskID = taskID
}

// SetSectionIndex 设置当前章节序号（升级：支持章节级 SSE 通知）
func (t *SEOTool) SetSectionIndex(sectionIndex int) {
	t.sectionIndex = sectionIndex
}

// Info 返回工具元数据（eino BaseTool 接口）
func (t *SEOTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "seo_optimize",
		Desc: `对已写好的文章段落或标题进行 SEO（搜索引擎优化）分析，提升文章在搜索引擎中的排名。

适用场景：
- 文章标题或段落标题缺乏吸引力，需要优化点击率时
- 文章中缺少与主题相关的核心关键词时
- 需要优化 title/meta description/关键词密度时
- 文章结构不清晰，需要改进 H2/H3 标题层级时

不适用场景：
- 已经是精炼的标题不需要修改
- 纯创意性内容不需要过度 SEO 化
- 短段落或过渡性内容

优化方向包括：标题吸引力、关键词布局、内容结构、可读性。`,
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"content": {
				Type:     schema.DataType("string"),
				Desc:     "需要 SEO 优化的文章标题或段落内容",
				Required: true,
			},
			"target_keywords": {
				Type: schema.DataType("string"),
				Desc: "目标关键词（逗号分隔），例如 '数字化转型, 企业, 2024'。如果不知道可以不填。",
			},
			"section_title": {
				Type: schema.DataType("string"),
				Desc: "当前段落的章节标题（如果是段落内容），用于优化标题层级结构",
			},
		}),
	}, nil
}

// InvokableRun 执行 SEO 优化（eino InvokableTool 接口）
func (t *SEOTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	var input seoInput
	if err := json.Unmarshal([]byte(argumentsInJSON), &input); err != nil {
		return "", fmt.Errorf("解析SEO优化参数失败: %w", err)
	}

	if input.Content == "" {
		return "", fmt.Errorf("content 参数不能为空")
	}

	// 构建 SEO 优化 Prompt
	optimizePrompt := fmt.Sprintf(`你是一位资深的 SEO 优化专家。请对以下文章内容进行 SEO 优化分析。

目标关键词：%s
当前章节：%s

待优化内容：
---
%s
---

请按以下格式输出优化结果：

## 1. 现有问题分析
列出当前内容在 SEO 方面的不足

## 2. 关键词优化
- 核心关键词出现频率和位置建议
- 建议补充的长尾关键词
- LSI（潜在语义索引）关键词建议

## 3. 标题优化（如果是文章标题或段落标题）
- 优化后的标题方案（含 SEO 分析）
- 标题中的关键词布局建议

## 4. meta description 建议（如果是文章开头部分）
- 建议的 meta description（120-158个字符）
- 包含的关键词

## 5. 结构优化
- H2/H3 标题层级建议
- 段落长度和可读性建议
- 内链和外链策略建议

如果内容已经具备良好的 SEO 表现，请直接说明，不做无意义的调整。`,
		input.TargetKeywords, input.SectionTitle, input.Content)

	msg, err := t.chatModel.Generate(ctx, []*schema.Message{
		schema.UserMessage(optimizePrompt),
	})
	if err != nil {
		return "", fmt.Errorf("SEO 优化失败: %w", err)
	}

	return msg.Content, nil
}
