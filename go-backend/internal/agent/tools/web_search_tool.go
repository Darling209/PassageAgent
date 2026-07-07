package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// searchInput 搜索工具输入参数
type searchInput struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results"`
}

// WebSearchTool 联网搜索工具
// 实现 eino 的 InvokableTool 接口，让 LLM 可以在生成过程中自主调用搜索
type WebSearchTool struct {
	searchService *service.WebSearchService
	sseManager    *common.SSEManager
	taskID        string
	sectionIndex  int // 章节序号（升级：支持章节级 SSE 通知）
}

// NewWebSearchTool 创建联网搜索工具
func NewWebSearchTool(searchService *service.WebSearchService, sseManager *common.SSEManager) *WebSearchTool {
	return &WebSearchTool{
		searchService: searchService,
		sseManager:    sseManager,
	}
}

// SetTaskID 设置当前任务 ID（每次调用时更新）
func (t *WebSearchTool) SetTaskID(taskID string) {
	t.taskID = taskID
}

// SetSectionIndex 设置当前章节序号（升级：支持章节级 SSE 通知）
func (t *WebSearchTool) SetSectionIndex(sectionIndex int) {
	t.sectionIndex = sectionIndex
}

// Info 返回工具元数据（eino BaseTool 接口）
func (t *WebSearchTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "web_search",
		Desc: `搜索互联网获取最新信息、案例、数据和参考资料。
适用场景：
- 需要查询最新统计数据或研究成果时
- 需要引述具体案例或事实时
- 需要确认某个技术细节或时间节点时
- 需要补充行业动态或趋势信息时
不适用场景：
- 常识性知识不需要搜索
- 纯观点表达或评论不需要搜索
返回结果包含标题、摘要和来源URL。`,
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"query": {
				Type:     schema.DataType("string"),
				Desc:     "搜索关键词，使用中文，精准描述需要查询的信息。格式建议：'{主题} {限定词}'",
				Required: true,
			},
			"max_results": {
				Type: schema.DataType("integer"),
				Desc: "期望返回的最大结果数，默认3，最大5。仅在确实需要更多信息时设置更大值",
			},
		}),
	}, nil
}

// InvokableRun 执行搜索（eino InvokableTool 接口）
func (t *WebSearchTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	var input searchInput
	if err := json.Unmarshal([]byte(argumentsInJSON), &input); err != nil {
		return "", fmt.Errorf("解析搜索参数失败: %w", err)
	}

	if input.Query == "" {
		return "", fmt.Errorf("query 参数不能为空")
	}

	// 限制结果数
	maxResults := input.MaxResults
	if maxResults <= 0 {
		maxResults = 3
	}
	if maxResults > 5 {
		maxResults = 5
	}

	// 检查搜索服务是否可用
	if t.searchService == nil || !t.searchService.IsAvailable() {
		return "联网搜索服务未配置，无法搜索。请基于已有知识继续写作。", nil
	}

	// 通知前端正在搜索（带章节信息）
	if t.sseManager != nil && t.taskID != "" {
		sseData := map[string]interface{}{
			"type":    common.SSEMsgSearchToolCall,
			"message": fmt.Sprintf("AI 正在搜索: %s", input.Query),
		}
		if t.sectionIndex > 0 {
			sseData["section"] = t.sectionIndex
		}
		t.sseManager.Send(t.taskID, sseData)
	}

	// 执行搜索
	results, err := t.searchService.SearchMultiple(ctx, []string{input.Query})
	if err != nil {
		log.Printf("WebSearchTool: 搜索失败, query=%s, error=%v", input.Query, err)
		return fmt.Sprintf("搜索失败: %v。请基于已有知识继续写作。", err), nil
	}

	// 限制结果数量
	if len(results) > maxResults {
		results = results[:maxResults]
	}

	return t.formatResults(results), nil
}

// formatResults 将搜索结果格式化为 LLM 友好的文本
func (t *WebSearchTool) formatResults(results []model.SearchResult) string {
	if len(results) == 0 {
		return "未找到相关搜索结果。"
	}

	var sb []byte
	sb = append(sb, fmt.Sprintf("搜索到 %d 条结果：\n\n", len(results))...)

	for i, r := range results {
		sb = append(sb, fmt.Sprintf("---\n")...)
		sb = append(sb, fmt.Sprintf("[%d] 标题: %s\n", i+1, r.Title)...)
		sb = append(sb, fmt.Sprintf("    摘要: %s\n", r.Content)...)
		sb = append(sb, fmt.Sprintf("    来源: %s\n\n", r.URL)...)
	}

	sb = append(sb, "注意：请基于搜索结果中的信息来丰富文章内容，并注明信息来源。"...)

	return string(sb)
}
