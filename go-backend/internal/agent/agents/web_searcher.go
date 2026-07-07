package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// WebSearchAgent 联网搜索 Agent
// 根据选题和大纲关键词，搜索最新的案例和数据作为文章参考素材
type WebSearchAgent struct {
	searchService   *service.WebSearchService
	agentLogService *service.AgentLogService
	sseManager      *common.SSEManager
}

// NewWebSearchAgent 创建联网搜索 Agent
func NewWebSearchAgent(searchService *service.WebSearchService, agentLogService *service.AgentLogService, sseManager *common.SSEManager) *WebSearchAgent {
	return &WebSearchAgent{
		searchService:   searchService,
		agentLogService: agentLogService,
		sseManager:      sseManager,
	}
}

// Execute 执行联网搜索任务
func (a *WebSearchAgent) Execute(ctx context.Context, state *model.ArticleState) error {
	log.Printf("WebSearchAgent 开始执行: topic=%s", state.Topic)

	// 创建日志记录
	startTime := time.Now()
	agentLog := &model.AgentLog{
		TaskID:    state.TaskID,
		AgentName: "agent_search_web",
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

	// 检查搜索服务是否可用
	if !a.searchService.IsAvailable() {
		log.Printf("WebSearchAgent: 搜索服务未配置，跳过联网搜索")
		agentLog.Status = "SKIPPED"
		skipMsg := "web search service not available"
		agentLog.ErrorMessage = &skipMsg
		return nil
	}

	// 构建搜索查询列表
	queries := a.buildSearchQueries(state)
	if len(queries) == 0 {
		log.Printf("WebSearchAgent: 无有效搜索查询，跳过")
		agentLog.Status = "SKIPPED"
		return nil
	}

	// 将输入数据转换为 JSON 格式
	inputDataJSON, _ := json.Marshal(map[string]interface{}{
		"topic":  state.Topic,
		"queries": queries,
	})
	inputDataStr := string(inputDataJSON)
	agentLog.InputData = &inputDataStr

	// 推送搜索开始消息
	a.sseManager.Send(state.TaskID, map[string]interface{}{
		"type":    common.SSEMsgSearchStreaming,
		"message": fmt.Sprintf("正在搜索 %d 个相关话题...", len(queries)),
	})

	// 并发执行搜索
	results, err := a.searchService.SearchMultiple(ctx, queries)
	if err != nil {
		log.Printf("WebSearchAgent: 搜索失败, error=%v", err)
		agentLog.Status = "FAILED"
		errMsg := err.Error()
		agentLog.ErrorMessage = &errMsg
		// 搜索失败不中断流程，只是没有参考素材
		return nil
	}

	state.SearchResults = results

	agentLog.Status = "SUCCESS"
	outputDataJSON, _ := json.Marshal(map[string]interface{}{
		"resultsCount": len(results),
		"queries":      queries,
		"message":      fmt.Sprintf("搜索到 %d 条参考素材", len(results)),
	})
	outputDataStr := string(outputDataJSON)
	agentLog.OutputData = &outputDataStr

	// 推送搜索完成消息
	a.sseManager.Send(state.TaskID, map[string]interface{}{
		"type":          common.SSEMsgSearchComplete,
		"resultsCount":  len(results),
		"searchResults": results,
	})

	log.Printf("WebSearchAgent: 搜索完成, results=%d", len(results))
	return nil
}

// buildSearchQueries 根据选题和大纲构建搜索查询
func (a *WebSearchAgent) buildSearchQueries(state *model.ArticleState) []string {
	var queries []string

	// 查询1：基于选题的通用搜索
	if state.Topic != "" {
		queries = append(queries, state.Topic+" 最新案例 数据")
	}

	// 查询2-3：基于大纲章节标题的搜索（取前2个章节）
	if state.Outline != nil {
		count := 0
		for _, section := range state.Outline.Sections {
			if count >= 2 {
				break
			}
			if section.Title != "" {
				queries = append(queries, section.Title+" 案例 趋势")
				count++
			}
		}
	}

	// 去重
	seen := make(map[string]bool)
	var uniqueQueries []string
	for _, q := range queries {
		q = strings.TrimSpace(q)
		if q != "" && !seen[q] {
			seen[q] = true
			uniqueQueries = append(uniqueQueries, q)
		}
	}

	return uniqueQueries
}
