package service

import (
	"log"
	"time"

	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/store"
	"gorm.io/gorm"
)

// CheckInService 签到服务
type CheckInService struct {
	db           *gorm.DB
	userStore    *store.UserStore
	checkInStore *store.CheckInStore
}

// NewCheckInService 创建签到服务
func NewCheckInService(db *gorm.DB, userStore *store.UserStore, checkInStore *store.CheckInStore) *CheckInService {
	return &CheckInService{db: db, userStore: userStore, checkInStore: checkInStore}
}

// CheckIn 每日签到：插入签到记录 + 配额 +1，事务保证原子性
func (s *CheckInService) CheckIn(user *model.User) (*model.CheckInVO, error) {
	today := time.Now().Format("2006-01-02")

	// VIP 和管理员无限配额，签到无意义，后端同样拒绝（防绕过前端直接调接口）
	if user.UserRole == common.AdminRole || user.UserRole == common.VIPRole {
		return nil, common.ErrOperation.WithMessage("VIP 会员无需签到，已享有无限配额")
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		inserted, err := s.checkInStore.TryCreate(tx, user.ID, today)
		if err != nil {
			return err
		}
		if !inserted {
			// 唯一索引命中 = 今日已签到
			return common.ErrOperation.WithMessage("今日已签到，明天再来吧")
		}
		// 签到记录 + 配额发放同事务
		return s.userStore.IncrementQuota(tx, user.ID)
	})
	if err != nil {
		if _, ok := err.(*common.AppError); ok {
			return nil, err
		}
		log.Printf("签到失败, userId=%d, err=%v", user.ID, err)
		return nil, common.ErrSystem
	}

	// 事务提交后再读最新配额（事务内读会读到旧值）
	fresh, err := s.userStore.GetByID(user.ID)
	if err != nil || fresh == nil {
		return nil, common.ErrSystem
	}

	log.Printf("签到成功, userId=%d, date=%s, quota=%d", user.ID, today, fresh.Quota)
	return &model.CheckInVO{CheckedIn: true, CheckInDate: today, Quota: fresh.Quota}, nil
}

// GetStatus 今日签到状态 + 最新配额
func (s *CheckInService) GetStatus(user *model.User) (*model.CheckInVO, error) {
	today := time.Now().Format("2006-01-02")

	checkedIn, err := s.checkInStore.Exists(user.ID, today)
	if err != nil {
		return nil, common.ErrSystem
	}

	fresh, err := s.userStore.GetByID(user.ID)
	if err != nil || fresh == nil {
		return nil, common.ErrSystem
	}

	return &model.CheckInVO{CheckedIn: checkedIn, CheckInDate: today, Quota: fresh.Quota}, nil
}
