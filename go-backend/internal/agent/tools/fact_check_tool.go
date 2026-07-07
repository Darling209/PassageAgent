package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// factCheckInput 事实核查工具输入参数
type factCheckInput struct {
	Content string `json:"content"`
	Context string `json:"context,omitempty"`
}

// FactCheckTool 事实核查工具
// 让 LLM 在生成正文后可以自主核查内容的准确性
type FactCheckTool struct {
	chatModel    model.ToolCallingChatModel
	taskID       string
	sectionIndex int // 章节序号（升级：支持章节级 SSE 通知）
}

// NewFactCheckTool 创建事实核查工具
func NewFactCheckTool(chatModel model.ToolCallingChatModel) *FactCheckTool {
	return &FactCheckTool{
		chatModel: chatModel,
	}
}

// SetTaskID 设置当前任务 ID
func (t *FactCheckTool) SetTaskID(taskID string) {
	t.taskID = taskID
}

// SetSectionIndex 设置当前章节序号（升级：支持章节级 SSE 通知）
func (t *FactCheckTool) SetSectionIndex(sectionIndex int) {
	t.sectionIndex = sectionIndex
}

// Info 返回工具元数据（eino BaseTool 接口）
func (t *FactCheckTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "fact_check",
		Desc: `对已写好的文章段落进行事实准确性核查。

适用场景：
- 文章中引用了具体数字、百分比、金额等数据时
- 提到了特定年份的事件、历史事实、时间节点时
- 涉及专业概念、术语定义、技术原理时
- 引用了人物言论、公司名称、产品信息时

不适用场景：
- 纯个人观点或主观评论
- 常识性知识（如水的沸点是100摄氏度）
- 你已经100%确定准确的信息

核查结果会指出哪句话可能有问题，并给出修正建议。`,
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"content": {
				Type:     schema.DataType("string"),
				Desc:     "需要核查的文章段落内容（建议每次核查 200-500 字，不要超过 1000 字）",
				Required: true,
			},
			"context": {
				Type: schema.DataType("string"),
				Desc: "可选，文章的主题和背景信息，帮助核查时理解上下文",
			},
		}),
	}, nil
}

// InvokableRun 执行事实核查（eino InvokableTool 接口）
func (t *FactCheckTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	var input factCheckInput
	if err := json.Unmarshal([]byte(argumentsInJSON), &input); err != nil {
		return "", fmt.Errorf("解析核查参数失败: %w", err)
	}

	if input.Content == "" {
		return "", fmt.Errorf("content 参数不能为空")
	}

	// 构建核查 Prompt（零-shot 事实核查）
	checkPrompt := fmt.Sprintf(`你是一位严格的事实核查员。请逐句核查以下文章内容的准确性。

文章主题背景：%s

待核查内容：
---
%s
---

请按以下格式逐条输出核查结果：
1. 标注可能有问题的具体语句
2. 说明为什么可能存在事实错误
3. 给出修正建议

如果没有发现任何事实问题，请回复："经核查，未发现明显事实错误。"

注意：
- 重点关注数字、年份、百分比等具体数据
- 关注专业术语和概念定义是否准确
- 对于不确定的问题，标注为"待确认"而非直接判定为错误
- 核查范围仅限于事实准确性，不评价写作质量`, input.Context, input.Content)

	msg, err := t.chatModel.Generate(ctx, []*schema.Message{
		schema.UserMessage(checkPrompt),
	})
	if err != nil {
		return "", fmt.Errorf("事实核查失败: %w", err)
	}

	return msg.Content, nil
}
