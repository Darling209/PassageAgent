package mq

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/yupi/ai-passage-creator/internal/config"
)

// TaskConsumer 任务队列消费者：worker 池并发消费 article.task.queue
// ack 语义：handler 成功（含业务失败已落库 FAILED 状态）→ Ack；
// handler 返回系统错误 → Nack(requeue=false) 进死信队列（由孤儿恢复调度器兜底重新投递）
type TaskConsumer struct {
	client  *Client
	cfg     config.RabbitMQConfig
	handler func(*TaskMessage) error // 由 app.go 注入 articleService.executeTask
	workers int
}

// NewTaskConsumer 创建任务消费者
func NewTaskConsumer(client *Client, cfg config.RabbitMQConfig, handler func(*TaskMessage) error, workers int) *TaskConsumer {
	if workers <= 0 {
		workers = 1
	}
	return &TaskConsumer{
		client:  client,
		cfg:     cfg,
		handler: handler,
		workers: workers,
	}
}

// Start 启动消费循环（阻塞直到 ctx 取消）；连接断开后自动重建 channel 继续消费
func (c *TaskConsumer) Start(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			log.Printf("[MQ] 任务消费者停止")
			return nil
		default:
		}

		ch, err := c.client.NewConsumeChannel(ctx)
		if err != nil {
			// 连接不可用（降级期间），稍后重试
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Duration(c.cfg.ReconnectIntervalSec) * time.Second):
			}
			continue
		}

		// 背压点：prefetch = worker 数，in-flight 消息不超 worker 池
		if err := ch.Qos(c.workers, 0, false); err != nil {
			ch.Close()
			continue
		}

		deliveries, err := ch.Consume(
			c.cfg.TaskQueue,
			"task-consumer", // consumer tag
			false,           // autoAck=false，手动确认
			false,           // exclusive
			false,           // noLocal
			false,           // noWait
			nil,
		)
		if err != nil {
			log.Printf("[MQ] 任务队列订阅失败: %v", err)
			ch.Close()
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Duration(c.cfg.ReconnectIntervalSec) * time.Second):
			}
			continue
		}

		log.Printf("[MQ] 任务消费者已订阅 %s（workers=%d）", c.cfg.TaskQueue, c.workers)
		c.consumeLoop(ctx, ch, deliveries) // 阻塞直到连接断开或 ctx 取消
		ch.Close()
	}
}

// consumeLoop 启动 worker 池处理投递；deliveries 关闭（连接断开）或 ctx 取消时返回
func (c *TaskConsumer) consumeLoop(ctx context.Context, ch *amqp.Channel, deliveries <-chan amqp.Delivery) {
	var wg sync.WaitGroup
	for i := 0; i < c.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case delivery, ok := <-deliveries:
					if !ok {
						return // 连接断开，channel 已关闭
					}
					c.handleDelivery(ch, delivery)
				}
			}
		}()
	}
	wg.Wait()
}

// handleDelivery 处理单条任务消息
func (c *TaskConsumer) handleDelivery(ch *amqp.Channel, delivery amqp.Delivery) {
	var msg TaskMessage
	if err := json.Unmarshal(delivery.Body, &msg); err != nil {
		log.Printf("[MQ] 任务消息反序列化失败，丢弃: %v", err)
		delivery.Nack(false, false) // 格式错误进死信
		return
	}

	start := time.Now()
	if err := c.handler(&msg); err != nil {
		log.Printf("[MQ] 任务执行系统错误，进死信队列, taskId=%s, type=%s, err=%v", msg.TaskID, msg.TaskType, err)
		delivery.Nack(false, false) // 不重回队列，进死信；由孤儿恢复兜底
		return
	}
	delivery.Ack(false)
	log.Printf("[MQ] 任务执行完成, taskId=%s, type=%s, 耗时=%v", msg.TaskID, msg.TaskType, time.Since(start))
}
