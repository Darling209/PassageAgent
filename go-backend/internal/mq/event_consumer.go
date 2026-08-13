package mq

import (
	"context"
	"encoding/json"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/yupi/ai-passage-creator/internal/config"
)

// EventConsumer 事件总线消费者：消费 notification.queue
// ack 语义：落库成功 → Ack；落库失败（DB 故障）→ Nack(requeue=false) 进死信（人工排查）
type EventConsumer struct {
	client  *Client
	cfg     config.RabbitMQConfig
	handler func(*EventMessage) error // 由 app.go 注入 notificationService.HandleEvent
}

// NewEventConsumer 创建事件消费者（事件处理轻量，单 worker 串行即可，保序）
func NewEventConsumer(client *Client, cfg config.RabbitMQConfig, handler func(*EventMessage) error) *EventConsumer {
	return &EventConsumer{
		client:  client,
		cfg:     cfg,
		handler: handler,
	}
}

// Start 启动消费循环（阻塞直到 ctx 取消）；连接断开后自动重建 channel 继续消费
func (c *EventConsumer) Start(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			log.Printf("[MQ] 事件消费者停止")
			return nil
		default:
		}

		ch, err := c.client.NewConsumeChannel(ctx)
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Duration(c.cfg.ReconnectIntervalSec) * time.Second):
			}
			continue
		}

		// 事件处理轻量且需保序（通知落库），prefetch=1 单 worker
		if err := ch.Qos(1, 0, false); err != nil {
			ch.Close()
			continue
		}

		deliveries, err := ch.Consume(
			c.cfg.NotificationQueue,
			"event-consumer",
			false, // autoAck=false
			false,
			false,
			false,
			nil,
		)
		if err != nil {
			log.Printf("[MQ] 通知队列订阅失败: %v", err)
			ch.Close()
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Duration(c.cfg.ReconnectIntervalSec) * time.Second):
			}
			continue
		}

		log.Printf("[MQ] 事件消费者已订阅 %s", c.cfg.NotificationQueue)
		for {
			select {
			case <-ctx.Done():
				ch.Close()
				return nil
			case delivery, ok := <-deliveries:
				if !ok {
					goto reconsume // 连接断开，重建 channel
				}
				c.handleDelivery(ch, delivery)
			}
		}
	reconsume:
		ch.Close()
	}
}

// handleDelivery 处理单条事件消息
func (c *EventConsumer) handleDelivery(ch *amqp.Channel, delivery amqp.Delivery) {
	var msg EventMessage
	if err := json.Unmarshal(delivery.Body, &msg); err != nil {
		log.Printf("[MQ] 事件消息反序列化失败，丢弃: %v", err)
		delivery.Nack(false, false)
		return
	}

	if err := c.handler(&msg); err != nil {
		log.Printf("[MQ] 事件处理失败，进死信队列, eventId=%s, type=%s, err=%v", msg.EventID, msg.Type, err)
		delivery.Nack(false, false)
		return
	}
	delivery.Ack(false)
}
