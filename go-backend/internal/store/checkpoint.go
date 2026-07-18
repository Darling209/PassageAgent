package store

import (
	"time"

	"github.com/yupi/ai-passage-creator/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CheckpointStore 检查点数据访问层
type CheckpointStore struct {
	db *gorm.DB
}

// NewCheckpointStore 创建检查点 Store
func NewCheckpointStore(db *gorm.DB) *CheckpointStore {
	return &CheckpointStore{db: db}
}

// Save 幂等写入检查点
// 使用 ON DUPLICATE KEY UPDATE 语义：如果 (taskId, checkpointKey) 已存在则更新
func (s *CheckpointStore) Save(cp *model.ArticleCheckpoint) error {
	return s.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "taskId"},
			{Name: "checkpointKey"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"checkpointData", "status", "retryCount", "errorMessage",
		}),
	}).Create(cp).Error
}

// GetByKey 按 taskId + checkpointKey 读取单个检查点
func (s *CheckpointStore) GetByKey(taskID, key string) (*model.ArticleCheckpoint, error) {
	var cp model.ArticleCheckpoint
	err := s.db.
		Where("taskId = ? AND checkpointKey = ?", taskID, key).
		First(&cp).Error
	if err != nil {
		return nil, err
	}
	return &cp, nil
}

// ListByTaskID 按 taskId 读取所有检查点
func (s *CheckpointStore) ListByTaskID(taskID string) ([]*model.ArticleCheckpoint, error) {
	var cps []*model.ArticleCheckpoint
	err := s.db.
		Where("taskId = ?", taskID).
		Order("createTime ASC").
		Find(&cps).Error
	if err != nil {
		return nil, err
	}
	return cps, nil
}

// DeleteByTaskID 删除某任务的所有检查点（生成完成后清理）
func (s *CheckpointStore) DeleteByTaskID(taskID string) error {
	return s.db.
		Where("taskId = ?", taskID).
		Delete(&model.ArticleCheckpoint{}).Error
}

// Delete 删除指定检查点（按 taskId + checkpointKey）
func (s *CheckpointStore) Delete(taskID, key string) error {
	return s.db.
		Where("taskId = ? AND checkpointKey = ?", taskID, key).
		Delete(&model.ArticleCheckpoint{}).Error
}

// FindOrphanTaskIDs 查找孤儿任务 ID（周期性扫描用）
// 返回所有状态为 PROCESSING 且 updateTime 超过指定时间的 taskId
// since 参数用于防止误判仍然在运行中的慢任务
func (s *CheckpointStore) FindOrphanTaskIDs(since time.Time) ([]string, error) {
	var taskIDs []string
	err := s.db.
		Model(&model.Article{}).
		Where("status = ? AND updateTime < ? AND isDelete = 0", model.StatusProcessing, since).
		Pluck("taskId", &taskIDs).Error
	if err != nil {
		return nil, err
	}
	return taskIDs, nil
}

// FindAllProcessingTaskIDs 查找所有处理中的任务 ID（服务启动时使用）
// 不加时间过滤——重启后所有 PROCESSING 任务都是孤儿（goroutine 已随进程死亡）
func (s *CheckpointStore) FindAllProcessingTaskIDs() ([]string, error) {
	var taskIDs []string
	err := s.db.
		Model(&model.Article{}).
		Where("status = ? AND isDelete = 0", model.StatusProcessing).
		Pluck("taskId", &taskIDs).Error
	if err != nil {
		return nil, err
	}
	return taskIDs, nil
}
