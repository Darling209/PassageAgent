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

// DashScopeImageService 阿里云 DashScope AI 生图服务（基于 qwen-image-2.0）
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

type dashScopeImageRequest struct {
	Model      string                    `json:"model"`
	Input      dashScopeImageInput       `json:"input"`
	Parameters dashScopeImageParameters  `json:"parameters"`
}

type dashScopeImageInput struct {
	Prompt string `json:"prompt"`
}

type dashScopeImageParameters struct {
	Size string `json:"size,omitempty"`
	N    int    `json:"n,omitempty"`
}

type dashScopeImageResponse struct {
	Output    dashScopeImageOutput `json:"output"`
	RequestID string               `json:"request_id"`
	Code      string               `json:"code"`
	Message   string               `json:"message"`
}

type dashScopeImageOutput struct {
	TaskStatus string                      `json:"task_status"`
	Results    []dashScopeImageResult      `json:"results"`
}

type dashScopeImageResult struct {
	URL string `json:"url"`
}

// ---------- 核心方法 ----------

// GenerateImageData 根据提示词生成图片数据
func (s *DashScopeImageService) GenerateImageData(prompt string) (*model.ImageData, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, fmt.Errorf("生图提示词为空")
	}

	size := s.config.Size
	if size == "" {
		size = "1024*1024"
	}

	reqBody := dashScopeImageRequest{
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
		return nil, fmt.Errorf("序列化请求失败: %w", err)
	}

	log.Printf("DashScope 开始生成图片, model=%s, size=%s, prompt=%s",
		s.config.Model, size, prompt)

	// 1. 调用 DashScope 图片生成 API
	apiURL := "https://dashscope.aliyuncs.com/api/v1/services/aigc/image-generation/generation"

	httpReq, err := http.NewRequest("POST", apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("创建 HTTP 请求失败: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+s.config.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("调用 DashScope API 失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DashScope API 返回错误状态 %d: %s", resp.StatusCode, string(respBytes))
	}

	// 2. 解析响应
	var dashResp dashScopeImageResponse
	if err := json.Unmarshal(respBytes, &dashResp); err != nil {
		return nil, fmt.Errorf("解析响应失败: %w", err)
	}

	if dashResp.Code != "" {
		return nil, fmt.Errorf("DashScope API 错误 [%s]: %s", dashResp.Code, dashResp.Message)
	}

	if dashResp.Output.TaskStatus != "SUCCEEDED" {
		return nil, fmt.Errorf("DashScope 生图未成功, taskStatus=%s", dashResp.Output.TaskStatus)
	}

	if len(dashResp.Output.Results) == 0 || dashResp.Output.Results[0].URL == "" {
		return nil, fmt.Errorf("DashScope 未返回图片 URL")
	}

	imageURL := dashResp.Output.Results[0].URL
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
