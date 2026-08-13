package store

import (
	"github.com/yupi/ai-passage-creator/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NotificationStore 站内通知数据存储（[MQ] 通知中心）
type NotificationStore struct {
	db *gorm.DB
}

// NewNotificationStore 创建通知存储实例
func NewNotificationStore(db *gorm.DB) *NotificationStore {
	return &NotificationStore{db: db}
}

// CreateIdempotent 幂等插入通知（eventId 冲突时忽略），返回是否为新插入
// 依赖 eventId 唯一索引，重复事件（webhook 重试/消费者重投）不产生重复通知
func (s *NotificationStore) CreateIdempotent(n *model.Notification) (bool, error) {
	result := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "eventId"}},
		DoNothing: true,
	}).Create(n)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// PageByUser 分页查询用户通知（创建时间倒序）
func (s *NotificationStore) PageByUser(userID int64, pageNum, pageSize int64) ([]*model.Notification, int64, error) {
	var list []*model.Notification
	var total int64

	query := s.db.Model(&model.Notification{}).Where("userId = ? AND isDelete = 0", userID)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("createTime DESC").
		Offset(int((pageNum - 1) * pageSize)).
		Limit(int(pageSize)).
		Find(&list).Error
	if err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// CountUnread 统计未读数
func (s *NotificationStore) CountUnread(userID int64) (int64, error) {
	var count int64
	err := s.db.Model(&model.Notification{}).
		Where("userId = ? AND isRead = 0 AND isDelete = 0", userID).
		Count(&count).Error
	return count, err
}

// MarkRead 标记已读（带 userId 防越权）
func (s *NotificationStore) MarkRead(userID int64, ids []int64) error {
	return s.db.Model(&model.Notification{}).
		Where("userId = ? AND id IN ? AND isRead = 0", userID, ids).
		Update("isRead", 1).Error
}

// MarkAllRead 全部标记已读
func (s *NotificationStore) MarkAllRead(userID int64) error {
	return s.db.Model(&model.Notification{}).
		Where("userId = ? AND isRead = 0 AND isDelete = 0", userID).
		Update("isRead", 1).Error
}

// AutoMigrate 自动迁移通知表
func (s *NotificationStore) AutoMigrate() error {
	return s.db.AutoMigrate(&model.Notification{})
}
