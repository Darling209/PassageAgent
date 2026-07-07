package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/model"
)

// DashScopeImageService 阿里云 DashScope AI 生图服务（基于通义万相 wanx 模型）
// wanx-v1 采用异步模式：创建任务 → 轮询结果 → 下载图片
type DashScopeImageService struct {
	config     config.DashScopeImageConfig
	httpClient *http.Client
}

// NewDashScopeImageService 创建 DashScope 生图服务
func NewDashScopeImageService(cfg config.DashScopeImageConfig) *DashScopeImageService {
	return &DashScopeImageService{
		config: cfg,
		httpClient: &http.Client{
			Timeout: 120 * time.Second, // 生图超时 120 秒
		},
	}
}

// GetMethod 返回方法名
func (s *DashScopeImageService) GetMethod() string {
	return common.ImageMethodNanoBanana
}

// IsAvailable 是否可用
func (s *DashScopeImageService) IsAvailable() bool {
	return s.config.APIKey != "" && s.config.Model != ""
}

// SearchImage DashScopeImage 是生成类服务，不实现此方法
func (s *DashScopeImageService) SearchImage(keywords string) (string, error) {
	return "", fmt.Errorf("DashScopeImage 是生成类服务，请使用 GetImageData")
}

// GetImageData 生成图片数据
func (s *DashScopeImageService) GetImageData(req *model.ImageRequest) (*model.ImageData, error) {
	prompt := req.GetEffectiveParam(true)
	return s.GenerateImageData(prompt)
}

// ---------- DashScope API 数据结构 ----------

// 创建任务请求体
type dashScopeTaskRequest struct {
	Model      string                   `json:"model"`
	Input      dashScopeImageInput      `json:"input"`
	Parameters dashScopeImageParameters `json:"parameters"`
}

type dashScopeImageInput struct {
	Prompt string `json:"prompt"`
}

type dashScopeImageParameters struct {
	Size string `json:"size,omitempty"`
	N    int    `json:"n,omitempty"`
}

// 创建任务响应（异步模式）
type dashScopeTaskResponse struct {
	Output    dashScopeTaskOutput `json:"output"`
	RequestID string              `json:"request_id"`
	Code      string              `json:"code"`
	Message   string              `json:"message"`
}

type dashScopeTaskOutput struct {
	TaskID     string `json:"task_id"`
	TaskStatus string `json:"task_status"`
}

// 查询任务结果响应
type dashScopeTaskResultResponse struct {
	Output    dashScopeTaskResultOutput `json:"output"`
	RequestID string                    `json:"request_id"`
	Code      string                    `json:"code"`
	Message   string                    `json:"message"`
}

type dashScopeTaskResultOutput struct {
	TaskID      string                 `json:"task_id"`
	TaskStatus  string                 `json:"task_status"`
	Results     []dashScopeImageResult `json:"results"`
	TaskMetrics *dashScopeTaskMetrics  `json:"task_metrics"`
}

type dashScopeImageResult struct {
	URL string `json:"url"`
}

type dashScopeTaskMetrics struct {
	Total     int `json:"TOTAL"`
	Succeeded int `json:"SUCCEEDED"`
	Failed    int `json:"FAILED"`
}

// ---------- 核心方法 ----------

// GenerateImageData 根据提示词生成图片数据
// wanx-v1 只支持异步模式：创建任务 → 轮询 → 下载
func (s *DashScopeImageService) GenerateImageData(prompt string) (*model.ImageData, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, fmt.Errorf("生图提示词为空")
	}

	size := s.config.Size
	if size == "" {
		size = "1024*1024"
	}

	log.Printf("DashScope 开始生成图片, model=%s, size=%s, prompt=%s",
		s.config.Model, size, prompt)

	// 1. 创建异步生图任务
	taskID, err := s.createTask(prompt, size)
	if err != nil {
		return nil, fmt.Errorf("创建生图任务失败: %w", err)
	}
	log.Printf("DashScope 生图任务已创建, taskID=%s", taskID)

	// 2. 轮询等待任务完成
	imageURL, err := s.waitForTask(taskID)
	if err != nil {
		return nil, fmt.Errorf("等待生图任务完成失败: %w", err)
	}
	log.Printf("DashScope 图片生成成功, url=%s", imageURL)

	// 3. 下载图片
	imageBytes, mimeType, err := s.downloadImage(imageURL)
	if err != nil {
		// 下载失败时，降级返回 URL（由 image_strategy 的 COS 上传逻辑兜底）
		log.Printf("下载图片失败, 返回 URL 模式: %v", err)
		return model.FromURL(imageURL), nil
	}

	log.Printf("DashScope 图片下载成功, size=%d bytes, mimeType=%s",
		len(imageBytes), mimeType)

	return model.FromBytes(imageBytes, mimeType), nil
}

// createTask 创建异步生图任务，返回 task_id
func (s *DashScopeImageService) createTask(prompt, size string) (string, error) {
	reqBody := dashScopeTaskRequest{
		Model: s.config.Model,
		Input: dashScopeImageInput{
			Prompt: prompt,
		},
		Parameters: dashScopeImageParameters{
			Size: size,
			N:    1,
		},
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("序列化请求失败: %w", err)
	}

	// wanx-v1 的正确端点：text2image/image-synthesis
	apiURL := "https://dashscope.aliyuncs.com/api/v1/services/aigc/text2image/image-synthesis"

	httpReq, err := http.NewRequest("POST", apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("创建 HTTP 请求失败: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+s.config.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	// wanx-v1 只支持异步模式，必须设置此头
	httpReq.Header.Set("X-DashScope-Async", "enable")

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("调用 DashScope API 失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("DashScope API 返回错误状态 %d: %s", resp.StatusCode, string(respBytes))
	}

	var taskResp dashScopeTaskResponse
	if err := json.Unmarshal(respBytes, &taskResp); err != nil {
		return "", fmt.Errorf("解析创建任务响应失败: %w, body=%s", err, string(respBytes))
	}

	if taskResp.Code != "" {
		return "", fmt.Errorf("DashScope API 错误 [%s]: %s", taskResp.Code, taskResp.Message)
	}

	if taskResp.Output.TaskID == "" {
		return "", fmt.Errorf("DashScope 未返回 task_id, body=%s", string(respBytes))
	}

	return taskResp.Output.TaskID, nil
}

// waitForTask 轮询等待异步任务完成，返回图片 URL
func (s *DashScopeImageService) waitForTask(taskID string) (string, error) {
	queryURL := fmt.Sprintf("https://dashscope.aliyuncs.com/api/v1/tasks/%s", taskID)

	// 最长等待 120 秒，每秒轮询一次
	maxAttempts := 120
	pollInterval := 1 * time.Second

	for attempt := 0; attempt < maxAttempts; attempt++ {
		time.Sleep(pollInterval)

		req, err := http.NewRequest("GET", queryURL, nil)
		if err != nil {
			return "", fmt.Errorf("创建查询请求失败: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+s.config.APIKey)

		resp, err := s.httpClient.Do(req)
		if err != nil {
			log.Printf("DashScope 查询任务状态失败 (attempt %d): %v", attempt+1, err)
			continue
		}

		respBytes, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			log.Printf("DashScope 读取查询响应失败 (attempt %d): %v", attempt+1, err)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			log.Printf("DashScope 查询任务返回非 200 (attempt %d): %d, body=%s",
				attempt+1, resp.StatusCode, string(respBytes))
			continue
		}

		var result dashScopeTaskResultResponse
		if err := json.Unmarshal(respBytes, &result); err != nil {
			log.Printf("DashScope 解析查询结果失败 (attempt %d): %v", attempt+1, err)
			continue
		}

		switch result.Output.TaskStatus {
		case "SUCCEEDED":
			if len(result.Output.Results) == 0 || result.Output.Results[0].URL == "" {
				return "", fmt.Errorf("任务成功但未返回图片 URL")
			}
			return result.Output.Results[0].URL, nil

		case "FAILED":
			return "", fmt.Errorf("生图任务失败, taskID=%s, code=%s, message=%s",
				taskID, result.Code, result.Message)

		case "CANCELED":
			return "", fmt.Errorf("生图任务已被取消, taskID=%s", taskID)

		case "UNKNOWN":
			return "", fmt.Errorf("任务不存在或状态未知, taskID=%s", taskID)

		case "PENDING", "RUNNING":
			// 继续等待
			if attempt%10 == 9 {
				log.Printf("DashScope 任务等待中... taskID=%s, status=%s, attempt=%d",
					taskID, result.Output.TaskStatus, attempt+1)
			}

		default:
			log.Printf("DashScope 未知任务状态: %s, taskID=%s", result.Output.TaskStatus, taskID)
		}
	}

	return "", fmt.Errorf("生图任务超时 (%ds), taskID=%s", maxAttempts, taskID)
}

// downloadImage 从 URL 下载图片
func (s *DashScopeImageService) downloadImage(url string) ([]byte, string, error) {
	resp, err := s.httpClient.Get(url)
	if err != nil {
		return nil, "", fmt.Errorf("下载图片失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("下载图片返回状态 %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("读取图片数据失败: %w", err)
	}

	mimeType := resp.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = "image/png"
	}

	return data, mimeType, nil
}
