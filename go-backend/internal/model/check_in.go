package model

import "time"

// CheckInRecord 签到记录实体
type CheckInRecord struct {
	ID          int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID      int64     `gorm:"column:userId;uniqueIndex:uk_user_date,priority:1" json:"userId"`
	CheckInDate string    `gorm:"column:checkInDate;type:date;uniqueIndex:uk_user_date,priority:2" json:"checkInDate"`
	CreateTime  time.Time `gorm:"column:createTime;autoCreateTime" json:"createTime"`
	UpdateTime  time.Time `gorm:"column:updateTime;autoUpdateTime" json:"updateTime"`
}

// TableName 指定表名
func (CheckInRecord) TableName() string {
	return "check_in_record"
}

// CheckInVO 签到响应（签到接口与状态接口共用）
type CheckInVO struct {
	CheckedIn   bool   `json:"checkedIn"`
	CheckInDate string `json:"checkInDate"`
	Quota       int    `json:"quota"`
}
