package service

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/mq"
	"github.com/yupi/ai-passage-creator/internal/store"
)

// NotificationService 站内通知服务（[MQ] 事件总线消费者 + REST 查询 + WS 实时推送）
type NotificationService struct {
	store *store.NotificationStore
	hub   *common.NotificationHub // [WS] 实时推送（nil = 仅落库不推送）
}

// NewNotificationService 创建通知服务
func NewNotificationService(store *store.NotificationStore) *NotificationService {
	return &NotificationService{store: store}
}

// SetHub [WS] 注入 WebSocket Hub（app.go 装配；nil = 不实时推送）
func (s *NotificationService) SetHub(hub *common.NotificationHub) {
	s.hub = hub
}

// List 分页查询通知列表
func (s *NotificationService) List(userID int64, pageNum, pageSize int64) (*model.PageResult, error) {
	if pageNum < 1 {
		pageNum = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 10
	}

	list, total, err := s.store.PageByUser(userID, pageNum, pageSize)
	if err != nil {
		log.Printf("查询通知列表失败, userId=%d, err=%v", userID, err)
		return nil, common.ErrSystem
	}

	records := make([]*model.NotificationVO, 0, len(list))
	for _, n := range list {
		records = append(records, &model.NotificationVO{
			ID:         n.ID,
			Type:       n.Type,
			Title:      n.Title,
			Content:    n.Content,
			IsRead:     n.IsRead,
			TaskID:     n.TaskID,
			CreateTime: n.CreateTime,
		})
	}
	return &model.PageResult{
		Total:    total,
		Records:  records,
		PageNum:  pageNum,
		PageSize: pageSize,
	}, nil
}

// UnreadCount 未读通知数
func (s *NotificationService) UnreadCount(userID int64) (int64, error) {
	count, err := s.store.CountUnread(userID)
	if err != nil {
		log.Printf("查询未读通知数失败, userId=%d, err=%v", userID, err)
		return 0, common.ErrSystem
	}
	return count, nil
}

// MarkRead 标记已读
func (s *NotificationService) MarkRead(userID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	if err := s.store.MarkRead(userID, ids); err != nil {
		log.Printf("标记通知已读失败, userId=%d, ids=%v, err=%v", userID, ids, err)
		return common.ErrSystem
	}
	return nil
}

// MarkAllRead 全部标记已读
func (s *NotificationService) MarkAllRead(userID int64) error {
	if err := s.store.MarkAllRead(userID); err != nil {
		log.Printf("全部标记已读失败, userId=%d, err=%v", userID, err)
		return common.ErrSystem
	}
	return nil
}

// HandleEvent 处理事件总线消息（EventConsumer / DirectEventSink 共用）
// 构造通知文案 → 幂等落库 → 新插入才实时推送；重复事件（eventId 命中唯一键）静默忽略
func (s *NotificationService) HandleEvent(ev *mq.EventMessage) error {
	title, content, taskID, ok := s.buildNotification(ev)
	if !ok {
		// 未识别的事件类型：仅记录日志，正常 Ack（不阻塞队列）
		log.Printf("[通知] 忽略未识别事件, type=%s, eventId=%s", ev.Type, ev.EventID)
		return nil
	}

	notification := &model.Notification{
		UserID:  ev.UserID,
		EventID: ev.EventID,
		Type:    ev.Type,
		Title:   title,
		Content: content,
		TaskID:  taskID,
	}
	created, err := s.store.CreateIdempotent(notification)
	if err != nil {
		return err
	}
	if !created {
		return nil // 重复事件（幂等键命中），不重复推送
	}

	log.Printf("[通知] 新通知已落库, userId=%d, type=%s, eventId=%s", ev.UserID, ev.Type, ev.EventID)

	// [WS] 实时推送（非阻塞，缓冲满丢弃；客户端可经 REST 回溯）
	if s.hub != nil && ev.UserID > 0 {
		msg, _ := json.Marshal(map[string]interface{}{
			"type": "notification",
			"data": &model.NotificationVO{
				ID:         notification.ID,
				Type:       notification.Type,
				Title:      notification.Title,
				Content:    notification.Content,
				IsRead:     notification.IsRead,
				TaskID:     notification.TaskID,
				CreateTime: notification.CreateTime,
			},
		})
		s.hub.PushToUser(ev.UserID, msg)
	}
	return nil
}

// buildNotification 按事件类型构造通知文案
// 返回 (title, content, taskID, 是否识别)；payload 为 map 时提取 title/quota 等上下文
func (s *NotificationService) buildNotification(ev *mq.EventMessage) (string, string, *string, bool) {
	payload, _ := ev.Payload.(map[string]interface{})
	getStr := func(key string) string {
		if payload == nil {
			return ""
		}
		if v, ok := payload[key].(string); ok {
			return v
		}
		return ""
	}

	switch ev.Type {
	case mq.EventTaskCompleted:
		if t := getStr("title"); t != "" {
			return "文章生成完成", fmt.Sprintf("《%s》已生成完成，快去查看吧", t), strPtr(ev.TaskID), true
		}
		return "文章生成完成", "您的文章已生成完成，快去查看吧", strPtr(ev.TaskID), true

	case mq.EventTaskFailed:
		if t := getStr("title"); t != "" {
			return "文章生成失败", fmt.Sprintf("《%s》生成失败，可点击恢复重试", t), strPtr(ev.TaskID), true
		}
		return "文章生成失败", "文章生成失败，可点击恢复重试", strPtr(ev.TaskID), true

	case mq.EventPaymentSucceeded:
		return "VIP 开通成功", "恭喜开通永久 VIP，无限创作配额已到账", nil, true

	case mq.EventCheckinCreated:
		// JSON 数字经 interface{} 反序列化为 float64
		if q, ok := payload["quota"].(float64); ok {
			return "签到成功", fmt.Sprintf("签到成功，创作配额 +1，当前配额 %d", int(q)), nil, true
		}
		return "签到成功", "签到成功，创作配额 +1", nil, true

	case mq.EventQuotaExhausted:
		return "创作配额不足", "创作失败，配额已用完；签到或升级 VIP 可继续创作", nil, true

	default:
		return "", "", nil, false
	}
}

// strPtr 字符串转指针（空串返回 nil，前端据此判断是否跳转任务详情）
func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
