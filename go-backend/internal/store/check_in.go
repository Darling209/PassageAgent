package store

import (
	"github.com/yupi/ai-passage-creator/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CheckInStore 签到记录数据存储
type CheckInStore struct {
	db *gorm.DB
}

// NewCheckInStore 创建签到记录存储实例
func NewCheckInStore(db *gorm.DB) *CheckInStore {
	return &CheckInStore{db: db}
}

// TryCreate 尝试插入签到记录，返回是否为新插入（false = 今日已签到）
// 依赖 (userId, checkInDate) 唯一索引，冲突时 OnConflict DoNothing 返回 0 影响行
func (s *CheckInStore) TryCreate(tx *gorm.DB, userID int64, checkInDate string) (bool, error) {
	record := &model.CheckInRecord{UserID: userID, CheckInDate: checkInDate}
	result := tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "userId"},
			{Name: "checkInDate"},
		},
		DoNothing: true,
	}).Create(record)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// Exists 查询用户某日是否已签到（供状态接口）
func (s *CheckInStore) Exists(userID int64, checkInDate string) (bool, error) {
	var count int64
	err := s.db.Model(&model.CheckInRecord{}).
		Where("userId = ? AND checkInDate = ?", userID, checkInDate).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// CountAll 统计全部签到记录数（供配额统计口径）
func (s *CheckInStore) CountAll() (int64, error) {
	var count int64
	err := s.db.Model(&model.CheckInRecord{}).Count(&count).Error
	return count, err
}

// AutoMigrate 自动迁移签到表
func (s *CheckInStore) AutoMigrate() error {
	return s.db.AutoMigrate(&model.CheckInRecord{})
}
