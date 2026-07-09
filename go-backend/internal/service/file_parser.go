package service

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/nguyenthenguyen/docx"
	"github.com/xuri/excelize/v2"
	"github.com/yupi/ai-passage-creator/internal/model"
)

// FileParserService 文档/表格解析服务
type FileParserService struct{}

// NewFileParserService 创建解析服务
func NewFileParserService() *FileParserService {
	return &FileParserService{}
}

// Parse 根据文件类型和 MIME 类型解析文件内容
func (p *FileParserService) Parse(fileType, mimeType string, data []byte) (string, error) {
	switch fileType {
	case model.FileTypeImage:
		// 图片不解析，由多模态 LLM 直接理解
		return "", nil
	case model.FileTypeDocument:
		return p.parseDocument(mimeType, data)
	case model.FileTypeTable:
		return p.parseTable(mimeType, data)
	default:
		return "", fmt.Errorf("不支持的文件类型: %s", fileType)
	}
}

// parseDocument 解析文档文件
func (p *FileParserService) parseDocument(mimeType string, data []byte) (string, error) {
	switch mimeType {
	case "text/plain":
		return string(data), nil
	case "text/markdown", "text/x-markdown":
		return string(data), nil
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return p.parseDocx(data)
	default:
		return string(data), nil
	}
}

// parseTable 解析表格文件
func (p *FileParserService) parseTable(mimeType string, data []byte) (string, error) {
	switch mimeType {
	case "text/csv":
		return p.parseCSV(data)
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return p.parseXlsx(data)
	default:
		return "", fmt.Errorf("不支持的表格类型: %s", mimeType)
	}
}

// parseDocx 使用 nguyenthenguyen/docx 提取 Word 文档文本
func (p *FileParserService) parseDocx(data []byte) (string, error) {
	// 将 bytes 写入临时文件（该库需要从文件读取）
	tmpFile, err := os.CreateTemp("", "ref-*.docx")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	defer os.Remove(tmpFile.Name())

	if _, err := tmpFile.Write(data); err != nil {
		return "", fmt.Errorf("写入临时文件失败: %w", err)
	}
	tmpFile.Close()

	// 使用 docx 库读取
	r, err := docx.ReadDocxFile(tmpFile.Name())
	if err != nil {
		return "", fmt.Errorf("读取 docx 失败: %w", err)
	}
	defer r.Close()

	editable := r.Editable()
	content := editable.GetContent()

	// 清理 XML 标签残留
	content = cleanXMLTags(content)
	return content, nil
}

// cleanXMLTags 清理残留的 XML/HTML 标签
func cleanXMLTags(content string) string {
	// 简单清理：移除 <w:...> 和 </w:...> 等 XML 标签
	var result strings.Builder
	inTag := false
	for i := 0; i < len(content); i++ {
		if content[i] == '<' {
			inTag = true
			continue
		}
		if content[i] == '>' {
			inTag = false
			continue
		}
		if !inTag {
			result.WriteByte(content[i])
		}
	}
	// 清理多余空白
	cleaned := strings.TrimSpace(result.String())
	// 合并连续空行
	lines := strings.Split(cleaned, "\n")
	var cleanedLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			cleanedLines = append(cleanedLines, trimmed)
		}
	}
	return strings.Join(cleanedLines, "\n")
}

// parseCSV 解析 CSV 为 Markdown 表格
func (p *FileParserService) parseCSV(data []byte) (string, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.LazyQuotes = true

	records, err := reader.ReadAll()
	if err != nil {
		return "", fmt.Errorf("解析 CSV 失败: %w", err)
	}

	if len(records) == 0 {
		return "", nil
	}

	return csvToMarkdownTable(records), nil
}

// parseXlsx 使用 excelize 解析 Excel 为 Markdown 表格
func (p *FileParserService) parseXlsx(data []byte) (string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("打开 xlsx 失败: %w", err)
	}
	defer f.Close()

	var result strings.Builder

	for _, sheetName := range f.GetSheetList() {
		rows, err := f.GetRows(sheetName)
		if err != nil || len(rows) == 0 {
			continue
		}

		result.WriteString(fmt.Sprintf("\n### Sheet: %s\n\n", sheetName))

		// 限制最大行数防止 OOM（最多200行）
		maxRows := len(rows)
		if maxRows > 200 {
			maxRows = 200
		}

		// 构建 Markdown 表格
		for i := 0; i < maxRows; i++ {
			result.WriteString("| ")
			result.WriteString(strings.Join(rows[i], " | "))
			result.WriteString(" |\n")

			// 表头后添加分隔行
			if i == 0 {
				result.WriteString("|")
				for range rows[i] {
					result.WriteString("------|")
				}
				result.WriteString("\n")
			}
		}

		if len(rows) > 200 {
			result.WriteString(fmt.Sprintf("\n*(表格共有 %d 行，仅展示前 200 行)*\n", len(rows)))
		}
	}

	return result.String(), nil
}

// csvToMarkdownTable 将 CSV 记录转为 Markdown 表格
func csvToMarkdownTable(records [][]string) string {
	if len(records) == 0 {
		return ""
	}

	var sb strings.Builder

	// 限制行数
	maxRows := len(records)
	if maxRows > 200 {
		maxRows = 200
	}

	for i := 0; i < maxRows; i++ {
		sb.WriteString("| ")
		sb.WriteString(strings.Join(records[i], " | "))
		sb.WriteString(" |\n")

		// 表头后添加分隔行
		if i == 0 {
			sb.WriteString("|")
			for range records[i] {
				sb.WriteString("------|")
			}
			sb.WriteString("\n")
		}
	}

	if len(records) > 200 {
		sb.WriteString(fmt.Sprintf("\n*(表格共有 %d 行，仅展示前 200 行)*\n", len(records)))
	}

	return sb.String()
}

// DetectFileType 根据 MIME 类型和扩展名判断文件类型分类
func DetectFileType(mimeType string) string {
	mimeType = strings.ToLower(mimeType)

	// 图片
	if strings.HasPrefix(mimeType, "image/") {
		return model.FileTypeImage
	}

	// 文档
	switch mimeType {
	case "text/plain", "text/markdown", "text/x-markdown",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return model.FileTypeDocument
	}

	// 表格
	switch mimeType {
	case "text/csv",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return model.FileTypeTable
	}

	return model.FileTypeDocument // 默认按文档处理
}

// log 包级日志
var parserLog = log.Default()
