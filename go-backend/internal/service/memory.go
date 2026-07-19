package service

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/store"
)

// MemoryService 记忆服务
// 通过 MemoryMiddleware 调用，不直接修改 Agent 代码
type MemoryService struct {
	store *store.MemoryStore
	cache *store.MemoryCache
}

// NewMemoryService 创建记忆服务
func NewMemoryService(store *store.MemoryStore, cache *store.MemoryCache) *MemoryService {
	return &MemoryService{store: store, cache: cache}
}

// GetSemanticContext 获取用户写作画像（用于注入 Prompt）
func (s *MemoryService) GetSemanticContext(ctx context.Context, userID int64) (string, error) {
	// 1. 读缓存
	cached, err := s.cache.GetSemanticProfile(ctx, userID)
	if err == nil && cached != "" {
		return cached, nil
	}

	// 2. 查数据库
	semantics, err := s.store.ListSemantic(ctx, userID)
	if err != nil || len(semantics) == 0 {
		return "", err
	}

	// 3. 构建文本
	text := "## 用户写作画像\n"
	hasEntry := false
	for _, sem := range semantics {
		if sem.Confidence >= 0.5 {
			text += fmt.Sprintf("- [%s] %s (置信度: %.0f%%)\n",
				sem.MemoryKey, sem.MemoryValue, sem.Confidence*100)
			hasEntry = true
		}
	}

	if !hasEntry {
		return "", nil
	}

	// 4. 写缓存
	_ = s.cache.CacheSemanticProfile(ctx, userID, text)

	return text, nil
}

// GetRelevantEpisodes 获取相关情景记忆
func (s *MemoryService) GetRelevantEpisodes(ctx context.Context, userID int64, phase string, limit int) ([]model.MemoryEpisode, error) {
	if limit <= 0 {
		limit = 3
	}
	episodeType := mapPhaseToEpisodeType(phase)
	return s.store.GetTopEpisodes(ctx, userID, episodeType, limit)
}

// GetWorkingMemoryContext 获取工作记忆上下文（对话历史文本）
func (s *MemoryService) GetWorkingMemoryContext(ctx context.Context, taskID string, maxTurns int) string {
	if maxTurns <= 0 {
		maxTurns = 5
	}

	// 1. 尝试从缓存读取
	cached, err := s.cache.GetWorkingMemory(ctx, taskID)
	if err == nil && cached != "" {
		return cached
	}

	// 2. 从数据库读取
	turns, err := s.store.GetConversationHistory(ctx, taskID, maxTurns)
	if err != nil || len(turns) == 0 {
		return ""
	}

	text := s.formatConversationHistory(turns)

	// 3. 写缓存
	_ = s.cache.CacheWorkingMemory(ctx, taskID, text)

	return text
}

// ArchiveEpisode 归档情景记忆
func (s *MemoryService) ArchiveEpisode(ctx context.Context, req model.EpisodeArchiveRequest) error {
	importance := req.Importance
	if importance <= 0 || importance > 1 {
		importance = 0.5 // 默认值
	}

	episode := &model.MemoryEpisode{
		EpisodeID:    fmt.Sprintf("ep_%s_%s_%d", req.TaskID, req.EpisodeType, time.Now().UnixMilli()),
		TaskID:       req.TaskID,
		UserID:       req.UserID,
		EpisodeType:  req.EpisodeType,
		Summary:      &req.Summary,
		KeyDecisions: req.KeyDecisions,
		UserFeedback: req.UserFeedback,
		Importance:   importance,
	}
	if err := s.store.CreateEpisode(ctx, episode); err != nil {
		log.Printf("MemoryService: 归档情景记忆失败: %v", err)
		return err
	}
	log.Printf("MemoryService: 已归档情景记忆, episodeID=%s, type=%s, importance=%.2f, hasDecisions=%v, hasFeedback=%v",
		episode.EpisodeID, req.EpisodeType, importance,
		req.KeyDecisions != nil, req.UserFeedback != nil)
	return nil
}

// RecordTurn 记录对话轮次
func (s *MemoryService) RecordTurn(ctx context.Context, turn model.MemoryConversation) error {
	if err := s.store.AddConversationTurn(ctx, &turn); err != nil {
		log.Printf("MemoryService: 记录对话轮次失败: %v", err)
		return err
	}

	// 失效工作记忆缓存（下次读取时重建）
	_ = s.cache.CacheWorkingMemory(ctx, turn.TaskID, "")

	return nil
}

// GetLastTurnIndex 获取任务最新对话轮次序号
func (s *MemoryService) GetLastTurnIndex(ctx context.Context, taskID string) (int, error) {
	return s.store.GetLastTurnIndex(ctx, taskID)
}

// BuildInjectionText 为简单 Agent（Prompt 级注入）构建记忆文本
// 这是 MemoryMiddleware.BuildInjectionText 的 Service 层等价方法
func (s *MemoryService) BuildInjectionText(ctx context.Context, userID int64, taskID, phase string, injectSemantic, injectEpisodic, injectWorking bool, maxEpisodic, maxConversation int) string {
	if userID == 0 {
		return ""
	}

	var sections []string

	if injectSemantic {
		text, err := s.GetSemanticContext(ctx, userID)
		if err == nil && text != "" {
			sections = append(sections, text)
		}
	}

	if injectEpisodic {
		episodes, err := s.GetRelevantEpisodes(ctx, userID, phase, maxEpisodic)
		if err == nil && len(episodes) > 0 {
			section := "## 历史写作经验\n"
			for _, ep := range episodes {
				if ep.Summary != nil {
					section += fmt.Sprintf("- %s\n", *ep.Summary)
				}
			}
			sections = append(sections, section)
		}
	}

	if injectWorking && taskID != "" {
		text := s.GetWorkingMemoryContext(ctx, taskID, maxConversation)
		if text != "" {
			sections = append(sections, text)
		}
	}

	if len(sections) == 0 {
		return ""
	}

	result := "## 用户偏好与历史经验\n以下记忆信息请你在写作时参考：\n\n"
	for i, s := range sections {
		if i > 0 {
			result += "\n---\n"
		}
		result += s
	}
	return result
}

// formatConversationHistory 格式化对话历史为文本
func (s *MemoryService) formatConversationHistory(turns []model.MemoryConversation) string {
	text := "## 本轮对话历史\n"
	for _, t := range turns {
		roleLabel := "用户"
		if t.Role == "ASSISTANT" {
			roleLabel = "AI"
		}
		text += fmt.Sprintf("%s: %s\n", roleLabel, t.Content)
	}
	return text
}

// mapPhaseToEpisodeType 将阶段映射为情景记忆类型
func mapPhaseToEpisodeType(phase string) string {
	switch phase {
	case "PHASE1_TITLE":
		return model.EpisodeTypeTitle
	case "PHASE2_OUTLINE":
		return model.EpisodeTypeOutline
	case "PHASE3_CONTENT":
		return model.EpisodeTypeContent
	case "OUTLINE_EDIT":
		return model.EpisodeTypeOutlineEdit
	default:
		return phase
	}
}
