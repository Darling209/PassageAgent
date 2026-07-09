package store

import (
	"time"

	"github.com/yupi/ai-passage-creator/internal/model"
	"gorm.io/gorm"
)

// ReferenceFileStore 参考文件数据存储
type ReferenceFileStore struct {
	db *gorm.DB
}

// NewReferenceFileStore 创建参考文件存储
func NewReferenceFileStore(db *gorm.DB) *ReferenceFileStore {
	return &ReferenceFileStore{db: db}
}

// Create 创建参考文件记录
func (s *ReferenceFileStore) Create(file *model.ReferenceFile) error {
	return s.db.Create(file).Error
}

// GetByFileID 根据文件ID获取
func (s *ReferenceFileStore) GetByFileID(fileID string) (*model.ReferenceFile, error) {
	var file model.ReferenceFile
	err := s.db.Where("fileId = ?", fileID).First(&file).Error
	if err != nil {
		return nil, err
	}
	return &file, nil
}

// ListByTaskID 根据任务ID获取文件列表
func (s *ReferenceFileStore) ListByTaskID(taskID string) ([]model.ReferenceFile, error) {
	var files []model.ReferenceFile
	err := s.db.Where("taskId = ? AND status != ?", taskID, model.FileStatusExpired).
		Order("createTime ASC").Find(&files).Error
	if err != nil {
		return nil, err
	}
	return files, nil
}

// UpdateStatus 更新文件状态
func (s *ReferenceFileStore) UpdateStatus(fileID, status string) error {
	updates := map[string]interface{}{
		"status": status,
	}
	if status == model.FileStatusExpired {
		now := time.Now()
		updates["expireTime"] = &now
	}
	return s.db.Model(&model.ReferenceFile{}).Where("fileId = ?", fileID).Updates(updates).Error
}

// BatchUpdateStatusByTaskID 批量更新任务关联的文件状态
func (s *ReferenceFileStore) BatchUpdateStatusByTaskID(taskID, status string) error {
	updates := map[string]interface{}{
		"status": status,
	}
	if status == model.FileStatusExpired {
		now := time.Now()
		updates["expireTime"] = &now
	}
	return s.db.Model(&model.ReferenceFile{}).
		Where("taskId = ? AND status != ?", taskID, model.FileStatusExpired).
		Updates(updates).Error
}

// DeleteByFileID 根据文件ID删除记录
func (s *ReferenceFileStore) DeleteByFileID(fileID string) error {
	return s.db.Where("fileId = ?", fileID).Delete(&model.ReferenceFile{}).Error
}

// FindExpired 查询已过期且超过保留期的文件
func (s *ReferenceFileStore) FindExpired(beforeTime time.Time) ([]model.ReferenceFile, error) {
	var files []model.ReferenceFile
	err := s.db.Where("status = ? AND expireTime IS NOT NULL AND expireTime < ?",
		model.FileStatusExpired, beforeTime).
		Limit(100).Find(&files).Error
	if err != nil {
		return nil, err
	}
	return files, nil
}

// FindInUseByTaskStatus 查找指定状态任务关联的未过期文件
func (s *ReferenceFileStore) FindInUseByTaskStatus(taskStatus string, beforeTime time.Time) ([]model.ReferenceFile, error) {
	var files []model.ReferenceFile
	err := s.db.Table("reference_file").
		Joins("JOIN article ON reference_file.taskId = article.taskId AND article.isDelete = 0").
		Where("reference_file.status = ? AND article.status = ? AND reference_file.createTime < ?",
			model.FileStatusInUse, taskStatus, beforeTime).
		Limit(100).
		Find(&files).Error
	if err != nil {
		return nil, err
	}
	return files, nil
}

// FindStalePending 查找创建后超时仍为PENDING状态的文件
func (s *ReferenceFileStore) FindStalePending(beforeTime time.Time) ([]model.ReferenceFile, error) {
	var files []model.ReferenceFile
	err := s.db.Table("reference_file").
		Joins("JOIN article ON reference_file.taskId = article.taskId AND article.isDelete = 0").
		Where("reference_file.status = ? AND article.status = ? AND reference_file.createTime < ?",
			model.FileStatusInUse, model.StatusPending, beforeTime).
		Limit(100).
		Find(&files).Error
	if err != nil {
		return nil, err
	}
	return files, nil
}
