package store

import (
	"context"

	"github.com/yupi/ai-passage-creator/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MemoryStore 记忆数据访问层（MySQL）
type MemoryStore struct {
	db *gorm.DB
}

// NewMemoryStore 创建记忆 Store
func NewMemoryStore(db *gorm.DB) *MemoryStore {
	return &MemoryStore{db: db}
}

// === 情景记忆 ===

// CreateEpisode 创建情景记忆
func (s *MemoryStore) CreateEpisode(ctx context.Context, ep *model.MemoryEpisode) error {
	return s.db.WithContext(ctx).Create(ep).Error
}

// GetTopEpisodes 获取用户指定类型的 Top N 条情景记忆（按重要性+时间排序）
func (s *MemoryStore) GetTopEpisodes(ctx context.Context, userID int64, episodeType string, limit int) ([]model.MemoryEpisode, error) {
	var episodes []model.MemoryEpisode
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND episode_type = ? AND is_delete = 0", userID, episodeType).
		Order("importance DESC, create_time DESC").
		Limit(limit).
		Find(&episodes).Error
	return episodes, err
}

// ListEpisodesByTask 获取任务下所有情景记忆
func (s *MemoryStore) ListEpisodesByTask(ctx context.Context, taskID string) ([]model.MemoryEpisode, error) {
	var episodes []model.MemoryEpisode
	err := s.db.WithContext(ctx).
		Where("task_id = ? AND is_delete = 0", taskID).
		Order("create_time DESC").
		Find(&episodes).Error
	return episodes, err
}

// UpdateEpisodeAccess 增加访问计数
func (s *MemoryStore) UpdateEpisodeAccess(ctx context.Context, episodeID string) error {
	return s.db.WithContext(ctx).
		Model(&model.MemoryEpisode{}).
		Where("episode_id = ?", episodeID).
		UpdateColumn("access_count", gorm.Expr("access_count + 1")).Error
}

// DeleteExpiredEpisodes 删除过期情景记忆（保留天数可配置）
func (s *MemoryStore) DeleteExpiredEpisodes(ctx context.Context, beforeTime interface{}) error {
	return s.db.WithContext(ctx).
		Where("create_time < ? AND importance < 0.3", beforeTime).
		Delete(&model.MemoryEpisode{}).Error
}

// === 语义记忆 ===

// UpsertSemantic 幂等写入语义记忆
func (s *MemoryStore) UpsertSemantic(ctx context.Context, sem *model.MemorySemantic) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "user_id"},
			{Name: "memory_type"},
			{Name: "memory_key"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"memory_value", "confidence", "evidence_count",
		}),
	}).Create(sem).Error
}

// ListSemantic 获取用户所有语义记忆
func (s *MemoryStore) ListSemantic(ctx context.Context, userID int64) ([]model.MemorySemantic, error) {
	var semantics []model.MemorySemantic
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND is_delete = 0", userID).
		Order("confidence DESC").
		Find(&semantics).Error
	return semantics, err
}

// === 对话记忆 ===

// AddConversationTurn 添加对话轮次
func (s *MemoryStore) AddConversationTurn(ctx context.Context, turn *model.MemoryConversation) error {
	return s.db.WithContext(ctx).Create(turn).Error
}

// GetConversationHistory 获取任务对话历史（最近 N 轮）
func (s *MemoryStore) GetConversationHistory(ctx context.Context, taskID string, maxTurns int) ([]model.MemoryConversation, error) {
	var turns []model.MemoryConversation
	err := s.db.WithContext(ctx).
		Where("task_id = ?", taskID).
		Order("turn_index DESC").
		Limit(maxTurns).
		Find(&turns).Error
	if err != nil {
		return nil, err
	}
	// 反转顺序（从旧到新）
	for i, j := 0, len(turns)-1; i < j; i, j = i+1, j-1 {
		turns[i], turns[j] = turns[j], turns[i]
	}
	return turns, nil
}

// GetLastTurnIndex 获取任务最新对话轮次序号
func (s *MemoryStore) GetLastTurnIndex(ctx context.Context, taskID string) (int, error) {
	var turn model.MemoryConversation
	err := s.db.WithContext(ctx).
		Where("task_id = ?", taskID).
		Order("turn_index DESC").
		First(&turn).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return 0, nil
		}
		return 0, err
	}
	return turn.TurnIndex, nil
}

// AutoMigrate 自动迁移记忆相关表
func (s *MemoryStore) AutoMigrate() error {
	return s.db.AutoMigrate(
		&model.MemoryEpisode{},
		&model.MemorySemantic{},
		&model.MemoryConversation{},
	)
}
