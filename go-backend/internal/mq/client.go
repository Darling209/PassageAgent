package mq

import (
	"context"
	"log"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/yupi/ai-passage-creator/internal/config"
)

// Client RabbitMQ 连接封装：单连接 + 发布/消费双 channel，支持断线自动重连
type Client struct {
	cfg       config.RabbitMQConfig
	conn      *amqp.Connection
	publishCh *amqp.Channel // 发布专用 channel
	mu        sync.Mutex
	connected bool
	closed    bool
	closeCh   chan struct{}
}

// NewClient 创建 MQ 客户端（不会自动连接，需显式 Connect）
func NewClient(cfg config.RabbitMQConfig) *Client {
	return &Client{
		cfg:     cfg,
		closeCh: make(chan struct{}),
	}
}

// Connect 建立连接并声明拓扑；失败返回错误（由调用方决定降级策略）
func (c *Client) Connect() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	conn, err := amqp.Dial(c.cfg.GetAMQPURL())
	if err != nil {
		return err
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return err
	}
	if err := DeclareTopology(ch, c.cfg); err != nil {
		ch.Close()
		conn.Close()
		return err
	}

	c.conn = conn
	c.publishCh = ch
	c.connected = true
	log.Printf("[MQ] RabbitMQ 连接成功: %s:%d%s", c.cfg.Host, c.cfg.Port, c.cfg.Vhost)

	// 断线自动重连（指数退避）
	go c.reconnectLoop(conn)
	return nil
}

// reconnectLoop 监听连接关闭事件并自动重连（指数退避）
func (c *Client) reconnectLoop(conn *amqp.Connection) {
	notifyClose := conn.NotifyClose(make(chan *amqp.Error, 1))
	interval := c.cfg.ReconnectIntervalSec
	const maxInterval = 30

	for {
		select {
		case <-c.closeCh:
			return
		case err := <-notifyClose:
			c.mu.Lock()
			c.connected = false
			c.mu.Unlock()
			if err != nil {
				log.Printf("[MQ] 连接断开，%d 秒后重连: %v", interval, err)
			}
			// 指数退避重连
			for {
				select {
				case <-c.closeCh:
					return
				case <-time.After(time.Duration(interval) * time.Second):
				}
				if newConn, ch, connErr := c.tryReconnect(); connErr == nil {
					c.mu.Lock()
					c.conn = newConn
					c.publishCh = ch
					c.connected = true
					c.mu.Unlock()
					log.Printf("[MQ] 重连成功: %s:%d", c.cfg.Host, c.cfg.Port)
					interval = c.cfg.ReconnectIntervalSec // 重连成功后重置退避
					notifyClose = newConn.NotifyClose(make(chan *amqp.Error, 1))
					break
				} else {
					log.Printf("[MQ] 重连失败，%d 秒后重试: %v", interval, connErr)
					interval *= 2
					if interval > maxInterval {
						interval = maxInterval
					}
				}
			}
		}
	}
}

// tryReconnect 尝试重新拨号并重建 channel + 拓扑
func (c *Client) tryReconnect() (*amqp.Connection, *amqp.Channel, error) {
	conn, err := amqp.Dial(c.cfg.GetAMQPURL())
	if err != nil {
		return nil, nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	if err := DeclareTopology(ch, c.cfg); err != nil {
		ch.Close()
		conn.Close()
		return nil, nil, err
	}
	return conn, ch, nil
}

// IsConnected 当前是否已连接
func (c *Client) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected
}

// PublishChannel 获取发布专用 channel（并发安全：单 channel 由 mutex 串行化发布）
func (c *Client) PublishChannel() (*amqp.Channel, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.connected || c.publishCh == nil {
		return nil, false
	}
	return c.publishCh, true
}

// NewConsumeChannel 为消费者新建独立 channel（每个消费者一条，互不影响）
func (c *Client) NewConsumeChannel(ctx context.Context) (*amqp.Channel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.connected || c.conn == nil {
		return nil, amqp.ErrClosed
	}
	return c.conn.Channel()
}

// Close 关闭连接（幂等）
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.closeCh)
	conn := c.conn
	c.conn = nil
	c.connected = false
	c.mu.Unlock()

	if conn != nil {
		conn.Close()
	}
	log.Printf("[MQ] RabbitMQ 连接已关闭")
}
