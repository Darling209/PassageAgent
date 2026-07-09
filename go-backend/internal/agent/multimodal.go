package agent

import (
	"github.com/cloudwego/eino/schema"
)

// BuildMultimodalUserMessage 构建"文本 + 多张图片"的用户消息
func BuildMultimodalUserMessage(textPrompt string, imageURLs []string) *schema.Message {
	var parts []schema.MessageInputPart

	// 先添加文本
	parts = append(parts, schema.MessageInputPart{
		Type: schema.ChatMessagePartTypeText,
		Text: textPrompt,
	})

	// 逐张添加图片
	for _, url := range imageURLs {
		u := url // 避免循环变量地址问题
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
