package common

import (
	"fmt"
	"strings"

	"github.com/yupi/ai-passage-creator/internal/model"
)

// BuildReferenceMaterialsText 构建参考素材文本（Phase1/2 使用摘要版，maxLen=0 表示不截断）
func BuildReferenceMaterialsText(materials []model.ReferenceMaterial, maxLen int) string {
	if len(materials) == 0 {
		return ""
	}

	var sb strings.Builder
	for i, m := range materials {
		sb.WriteString(fmt.Sprintf("\n--- 参考资料 %d: %s (%s) ---\n", i+1, m.FileName, m.FileType))
		if m.FileType == model.FileTypeImage {
			sb.WriteString(fmt.Sprintf("[图片：%s（内容由多模态模型直接理解）]\n", m.FileName))
		} else {
			text := m.ParsedText
			if maxLen > 0 && len(text) > maxLen {
				text = text[:maxLen] + "\n...(内容过长，已截断)"
			}
			sb.WriteString(text)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// BuildReferenceMaterialsFullText 构建参考素材全文（Phase3 正文阶段使用）
func BuildReferenceMaterialsFullText(materials []model.ReferenceMaterial) string {
	return BuildReferenceMaterialsText(materials, 0)
}

// CollectImageURLs 收集参考素材中的图片 URL
func CollectImageURLs(materials []model.ReferenceMaterial) []string {
	var urls []string
	for _, m := range materials {
		if m.FileType == model.FileTypeImage && m.ImageURL != "" {
			urls = append(urls, m.ImageURL)
		}
	}
	return urls
}

// BuildReferenceImagesDesc 构建参考图片说明文本
func BuildReferenceImagesDesc(materials []model.ReferenceMaterial) string {
	imageCount := 0
	for _, m := range materials {
		if m.FileType == model.FileTypeImage {
			imageCount++
		}
	}
	if imageCount == 0 {
		return ""
	}

	return fmt.Sprintf(`

【用户提供了 %d 张参考图片（见上方的图片附件）】
请仔细观察这些图片，理解其内容，在创作中参考图片信息：
- 如果图片包含图表/数据，请在文章中分析和引用
- 如果图片展示场景/产品，请在文章中进行描述
- 如果图片是示意图/流程图，请理解其逻辑并在文章中阐述
- 参考图片的视觉风格可作为文章配图的参考方向`, imageCount)
}

// BuildTextOnlyReferenceSection 构建纯文本参考素材（用于 Phase1/Phase2）
func BuildTextOnlyReferenceSection(materials []model.ReferenceMaterial) string {
	if len(materials) == 0 {
		return ""
	}

	summary := BuildReferenceMaterialsText(materials, 1000)

	return fmt.Sprintf(`

【用户提供的参考素材】以下是用户上传的参考资料摘要，请在创作中充分参考：
%s

要求：
- 如果参考素材中有具体的数据、案例、观点，应在文章中合理引用
- 参考素材的风格和语调可作为文章风格的参考
- 不要直接复制粘贴参考素材的内容，要进行加工和再创作
- 如果参考素材中的信息与你的知识冲突，优先采用用户提供的资料
- 在处理表格数据时，可以提取关键数字和趋势进行解读`, summary)
}

// BuildFullReferenceSection 构建完整参考素材（用于 Phase3 正文阶段）
func BuildFullReferenceSection(materials []model.ReferenceMaterial) string {
	textMaterials := BuildReferenceMaterialsFullText(materials)
	if textMaterials == "" {
		return ""
	}

	return fmt.Sprintf(`

【用户提供的参考素材 — 全文】以下是用户上传的完整参考资料，请在撰写正文时充分参考：
%s

要求：
- 文章中应引用参考素材中的真实数据、案例和观点
- 对表格数据进行分析和解读，提取有洞察力的发现
- 保持文章原创性，对参考素材进行再创作而非直接复制
- 引用具体数据时保持准确性`, textMaterials)
}
