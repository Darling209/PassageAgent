package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/model"
)

// WebSearchService 联网搜索服务（基于 Tavily API）
type WebSearchService struct {
	apiKey     string
	maxResults int
	client     *http.Client
}

// NewWebSearchService 创建联网搜索服务
func NewWebSearchService(cfg config.WebSearchConfig) *WebSearchService {
	maxResults := cfg.MaxResults
	if maxResults <= 0 {
		maxResults = 5
	}
	return &WebSearchService{
		apiKey:     cfg.APIKey,
		maxResults: maxResults,
		client:     &http.Client{},
	}
}

// IsAvailable 搜索服务是否可用
func (s *WebSearchService) IsAvailable() bool {
	return s.apiKey != ""
}

// Search 执行联网搜索
func (s *WebSearchService) Search(ctx context.Context, query string) ([]model.SearchResult, error) {
	if !s.IsAvailable() {
		return nil, fmt.Errorf("web search service not available: API key not configured")
	}

	log.Printf("WebSearchService: 开始搜索, query=%s", query)

	// 构建 Tavily Search API 请求
	requestBody := map[string]interface{}{
		"query":       query,
		"max_results": s.maxResults,
		"topic":       "general",
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.tavily.com/search", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.apiKey)

	resp, err := s.client.Do(req)
	if err != nil {
		log.Printf("WebSearchService: 请求失败, error=%v", err)
		return nil, fmt.Errorf("search request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		log.Printf("WebSearchService: API 返回错误, status=%d, body=%s", resp.StatusCode, string(respBody))
		return nil, fmt.Errorf("tavily API error: status=%d", resp.StatusCode)
	}

	// 解析响应
	var tavilyResp struct {
		Results []struct {
			Title   string  `json:"title"`
			URL     string  `json:"url"`
			Content string  `json:"content"`
			Score   float64 `json:"score"`
		} `json:"results"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&tavilyResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	// 转换为内部结构
	var results []model.SearchResult
	for _, r := range tavilyResp.Results {
		if r.Content == "" {
			continue
		}
		results = append(results, model.SearchResult{
			Title:   r.Title,
			URL:     r.URL,
			Content: r.Content,
		})
	}

	log.Printf("WebSearchService: 搜索完成, query=%s, results=%d", query, len(results))
	return results, nil
}

// SearchMultiple 并发搜索多个查询，合并去重后返回
func (s *WebSearchService) SearchMultiple(ctx context.Context, queries []string) ([]model.SearchResult, error) {
	type queryResult struct {
		results []model.SearchResult
		err     error
	}

	ch := make(chan queryResult, len(queries))

	for _, q := range queries {
		go func(query string) {
			results, err := s.Search(ctx, query)
			ch <- queryResult{results: results, err: err}
		}(q)
	}

	// 收集所有结果
	var allResults []model.SearchResult
	seenURLs := make(map[string]bool)

	for i := 0; i < len(queries); i++ {
		qr := <-ch
		if qr.err != nil {
			log.Printf("WebSearchService: 搜索查询失败, error=%v", qr.err)
			continue
		}
		for _, r := range qr.results {
			if !seenURLs[r.URL] {
				seenURLs[r.URL] = true
				allResults = append(allResults, r)
			}
		}
	}

	// 限制最大结果数
	if len(allResults) > s.maxResults {
		allResults = allResults[:s.maxResults]
	}

	log.Printf("WebSearchService: 多查询搜索完成, queries=%d, totalResults=%d", len(queries), len(allResults))
	return allResults, nil
}
