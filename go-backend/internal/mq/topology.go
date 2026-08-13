package mq

import (
	"log"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/yupi/ai-passage-creator/internal/config"
)

// DeclareTopology 幂等声明 RabbitMQ 拓扑（exchange/queue/binding），重复调用无害
func DeclareTopology(ch *amqp.Channel, cfg config.RabbitMQConfig) error {
	// 任务 exchange（direct）+ 死信 exchange
	if err := ch.ExchangeDeclare(cfg.TaskExchange, "direct", true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.ExchangeDeclare(cfg.DeadExchange, "direct", true, false, false, false, nil); err != nil {
		return err
	}
	// 事件 exchange（topic）
	if err := ch.ExchangeDeclare(cfg.EventExchange, "topic", true, false, false, false, nil); err != nil {
		return err
	}

	// 死信队列（人工排查）
	if _, err := ch.QueueDeclare(cfg.DeadQueue, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.QueueBind(cfg.DeadQueue, "#", cfg.DeadExchange, false, nil); err != nil {
		return err
	}

	// 任务队列（durable，超限/拒绝消息进死信 exchange）
	taskQueueArgs := amqp.Table{"x-dead-letter-exchange": cfg.DeadExchange}
	if _, err := ch.QueueDeclare(cfg.TaskQueue, true, false, false, false, taskQueueArgs); err != nil {
		return err
	}
	for _, taskType := range []string{TaskPhase1, TaskPhase2, TaskPhase3, TaskRegenChapter, TaskRegenFull} {
		if err := ch.QueueBind(cfg.TaskQueue, taskType, cfg.TaskExchange, false, nil); err != nil {
			return err
		}
	}

	// 通知队列（事件总线唯一消费者，binding event.#）
	if _, err := ch.QueueDeclare(cfg.NotificationQueue, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.QueueBind(cfg.NotificationQueue, "event.#", cfg.EventExchange, false, nil); err != nil {
		return err
	}

	log.Printf("[MQ] 拓扑声明完成: task=%s, event=%s, dead=%s", cfg.TaskQueue, cfg.NotificationQueue, cfg.DeadQueue)
	return nil
}
