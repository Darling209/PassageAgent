package mq

import (
	"context"
	"encoding/json"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// EventSink 事件出口抽象：业务层不关心事件走 MQ 还是直连处理
// 实现1: MQEventSink（走 RabbitMQ 事件总线）
// 实现2: DirectEventSink（MQ 关闭时直连通知服务，app.go 装配）
type EventSink interface {
	Publish(ev *EventMessage) error
}

// MQEventSink 经 RabbitMQ 发布事件
type MQEventSink struct {
	publisher *Publisher
}

// NewMQEventSink 创建 MQ 事件出口
func NewMQEventSink(publisher *Publisher) *MQEventSink {
	return &MQEventSink{publisher: publisher}
}

// Publish 发布事件到事件总线
func (s *MQEventSink) Publish(ev *EventMessage) error {
	return s.publisher.PublishEvent(ev)
}

// DirectEventSink 事件直连出口：MQ 不可用时直接调用处理器（进程内同步落库 + WS 推送）
type DirectEventSink struct {
	handler func(*EventMessage) error
}

// NewDirectEventSink 创建直连事件出口（handler 由 app.go 注入 notificationService.HandleEvent）
func NewDirectEventSink(handler func(*EventMessage) error) *DirectEventSink {
	return &DirectEventSink{handler: handler}
}

// Publish 直连处理事件；handler 未注入时静默丢弃
func (s *DirectEventSink) Publish(ev *EventMessage) error {
	if s.handler == nil {
		return nil
	}
	return s.handler(ev)
}

// FallbackEventSink 组合出口：优先走 MQ，失败降级直连（防 MQ 中途挂掉时事件丢失）
type FallbackEventSink struct {
	primary  EventSink
	fallback EventSink
}

// NewFallbackEventSink 创建组合出口（fallback 可为 nil）
func NewFallbackEventSink(primary, fallback EventSink) *FallbackEventSink {
	return &FallbackEventSink{primary: primary, fallback: fallback}
}

// Publish 优先主出口，失败降级到备用出口
func (s *FallbackEventSink) Publish(ev *EventMessage) error {
	if err := s.primary.Publish(ev); err != nil {
		if s.fallback != nil {
			return s.fallback.Publish(ev)
		}
		return err
	}
	return nil
}

// Publisher MQ 发布器：任务消息与事件消息的发送入口
// 所有发布在 client 的 publishCh 上串行执行（Client 内部互斥），
// MQ 不可用时返回错误，由上层（service 层）决定降级策略
type Publisher struct {
	client *Client
	cfg    TaskTopologyConfig
}

// TaskTopologyConfig 发布所需的拓扑配置（精简版，避免发布层依赖完整配置）
type TaskTopologyConfig struct {
	TaskExchange  string
	EventExchange string
}

// NewPublisher 创建发布器；client 为 nil 表示 MQ 不可用（发布恒失败）
func NewPublisher(client *Client, cfg TaskTopologyConfig) *Publisher {
	return &Publisher{client: client, cfg: cfg}
}

// PublishTask 发布任务消息（routing key = TaskType）
func (p *Publisher) PublishTask(msg *TaskMessage) error {
	return p.publish(p.cfg.TaskExchange, msg.TaskType, msg)
}

// PublishEvent 发布事件消息（routing key = "event." + Type）
func (p *Publisher) PublishEvent(msg *EventMessage) error {
	return p.publish(p.cfg.EventExchange, "event."+msg.Type, msg)
}

// publish 序列化并发布消息（persistent 持久化投递）
func (p *Publisher) publish(exchange, routingKey string, msg interface{}) error {
	if p.client == nil {
		return amqp.ErrClosed
	}
	ch, ok := p.client.PublishChannel()
	if !ok {
		return amqp.ErrClosed
	}

	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return ch.PublishWithContext(ctx,
		exchange,
		routingKey,
		false, // mandatory
		false, // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent, // 消息持久化
			Body:         body,
		},
	)
}
