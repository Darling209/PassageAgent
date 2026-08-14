package mq

import (
	"time"

	"github.com/yupi/ai-passage-creator/internal/model"
)

// TaskType 任务类型常量（同时作为 article.task exchange 的 routing key）
const (
	TaskPhase1       = "task.phase1"       // 阶段1：生成标题
	TaskPhase2       = "task.phase2"       // 阶段2：生成大纲
	TaskPhase3       = "task.phase3"       // 阶段3：生成正文+配图
	TaskRegenChapter = "task.regen_chapter" // 章节重生成
	TaskRegenFull    = "task.regen_full"    // 全文重生成
)

// EventType 事件类型常量（topic exchange 的 routing key 后缀，routing key = event.<type>）
const (
	EventTaskCompleted    = "task.completed"     // 文章生成完成
	EventTaskFailed       = "task.failed"        // 文章生成失败
	EventPaymentSucceeded = "payment.succeeded"  // 支付成功开通 VIP
	EventCheckinCreated   = "checkin.created"    // 签到成功
	EventQuotaExhausted   = "quota.exhausted"    // 配额耗尽创建失败
)

// TaskMessage 任务队列消息体
type TaskMessage struct {
	TaskID             string                     `json:"taskId"`
	TaskType           string                     `json:"taskType"` // TaskPhase1/2/3/TaskRegenChapter/TaskRegenFull
	Topic              string                     `json:"topic,omitempty"`
	Style              string                     `json:"style,omitempty"`
	ReferenceMaterials []model.ReferenceMaterial  `json:"referenceMaterials,omitempty"`
	SupplementInfo     string                     `json:"supplementInfo,omitempty"`
	SectionIndex       int                        `json:"sectionIndex,omitempty"`
	EpisodeToArchive   *model.EpisodeArchiveRequest `json:"episodeToArchive,omitempty"`
	PublishedAt        int64                      `json:"publishedAt"` // Unix 毫秒
}

// NewTaskMessage 创建任务消息并自动填充发布时间
func NewTaskMessage(taskID, taskType string) *TaskMessage {
	return &TaskMessage{
		TaskID:      taskID,
		TaskType:    taskType,
		PublishedAt: time.Now().UnixMilli(),
	}
}

// EventMessage 事件总线消息体
type EventMessage struct {
	EventID    string      `json:"eventId"` // UUID，通知落库幂等键
	Type       string      `json:"type"`    // EventTaskCompleted 等
	UserID     int64       `json:"userId"`  // 通知路由目标（0 = 无用户，不推送）
	TaskID     string      `json:"taskId,omitempty"`
	OccurredAt int64       `json:"occurredAt"` // Unix 毫秒
	Payload    interface{} `json:"payload,omitempty"`
}

// NewEventMessage 创建事件消息（eventID 由调用方传入以支持幂等，occurredAt 自动填充）
func NewEventMessage(eventID, eventType string, userID int64) *EventMessage {
	return &EventMessage{
		EventID:    eventID,
		Type:       eventType,
		UserID:     userID,
		OccurredAt: time.Now().UnixMilli(),
	}
}
