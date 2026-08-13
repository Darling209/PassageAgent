package model

import "time"

// Notification 站内通知实体（[MQ] 事件总线落库）
type Notification struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID     int64     `gorm:"column:userId;index:idx_user_read_time,priority:1" json:"userId"`
	EventID    string    `gorm:"column:eventId;size:64;uniqueIndex:uk_event" json:"eventId"` // 事件幂等键
	Type       string    `gorm:"column:type;size:32" json:"type"`                            // task.completed/task.failed/payment.succeeded/checkin.created
	Title      string    `gorm:"column:title;size:128" json:"title"`
	Content    string    `gorm:"column:content;size:512" json:"content"`
	IsRead     int       `gorm:"column:isRead;default:0;index:idx_user_read_time,priority:2" json:"isRead"`
	TaskID     *string   `gorm:"column:taskId;size:64" json:"taskId"` // 关联任务，前端点击跳转 /article/:taskId
	CreateTime time.Time `gorm:"column:createTime;autoCreateTime;index:idx_user_read_time,priority:3" json:"createTime"`
	UpdateTime time.Time `gorm:"column:updateTime;autoUpdateTime" json:"updateTime"`
	IsDelete   int       `gorm:"column:isDelete;default:0" json:"-"`
}

// TableName 指定表名
func (Notification) TableName() string {
	return "notification"
}

// NotificationVO 通知响应（列表项）
type NotificationVO struct {
	ID         int64     `json:"id"`
	Type       string    `json:"type"`
	Title      string    `json:"title"`
	Content    string    `json:"content"`
	IsRead     int       `json:"isRead"`
	TaskID     *string   `json:"taskId"`
	CreateTime time.Time `json:"createTime"`
}
