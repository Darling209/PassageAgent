package common

import (
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// NotificationHub WebSocket 通知中心（[MQ] 站内通知实时推送）
// 单实例进程内广播（通知已落库，多实例广播可后续用 ws.push fanout 扩展）
type NotificationHub struct {
	clients map[int64]map[*wsClient]struct{} // userId -> 连接集合（多端支持）
	mu      sync.RWMutex

	maxConnPerUser int // 每用户最大连接数，防刷
}

const (
	writeWait      = 10 * time.Second // 写超时
	pongWait       = 60 * time.Second // 读超时（浏览器自动回 Pong 重置）
	pingPeriod     = 30 * time.Second // 服务端 Ping 间隔
	maxMessageSize = 512              // 读消息大小上限（客户端不应发业务消息）
	sendBufferSize = 16               // 每连接发送缓冲，写满丢弃（通知可回溯，丢弃无害）
)

// wsClient 单个 WS 连接
type wsClient struct {
	userID int64
	conn   *websocket.Conn
	send   chan []byte
}

// NewNotificationHub 创建通知 Hub
func NewNotificationHub() *NotificationHub {
	return &NotificationHub{
		clients:        make(map[int64]map[*wsClient]struct{}),
		maxConnPerUser: 3,
	}
}

// Add 注册连接并启动读写循环；超过单用户连接上限返回 false（调用方应关闭连接）
func (h *NotificationHub) Add(userID int64, conn *websocket.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.clients[userID]) >= h.maxConnPerUser {
		return false
	}
	client := &wsClient{userID: userID, conn: conn, send: make(chan []byte, sendBufferSize)}
	if h.clients[userID] == nil {
		h.clients[userID] = make(map[*wsClient]struct{})
	}
	h.clients[userID][client] = struct{}{}

	go client.writePump(h.remove)
	go client.readPump(h.remove)
	return true
}

// remove 注销连接（幂等：由 writePump/readPump 退出时调用）
func (h *NotificationHub) remove(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if set, ok := h.clients[c.userID]; ok {
		if _, exists := set[c]; exists {
			delete(set, c)
			close(c.send)
			c.conn.Close()
		}
		if len(set) == 0 {
			delete(h.clients, c.userID)
		}
	}
}

// PushToUser 向用户所有连接推送消息（非阻塞，缓冲满则丢弃）
func (h *NotificationHub) PushToUser(userID int64, message []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for c := range h.clients[userID] {
		select {
		case c.send <- message:
		default:
			// 缓冲满丢弃：通知已落库，客户端可通过 REST 拉取回溯
		}
	}
}

// CloseAll 关闭所有连接（优雅关闭时调用：发送 close 帧后由 readPump 触发清理）
func (h *NotificationHub) CloseAll() {
	h.mu.RLock()
	var conns []*wsClient
	for _, set := range h.clients {
		for c := range set {
			conns = append(conns, c)
		}
	}
	h.mu.RUnlock()

	closeMsg := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "server shutdown")
	for _, c := range conns {
		_ = c.conn.WriteControl(websocket.CloseMessage, closeMsg, time.Now().Add(time.Second))
	}
}

// writePump 写循环：下发消息 + Ping 保活
func (c *wsClient) writePump(onClose func(*wsClient)) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		onClose(c)
	}()

	for {
		select {
		case message, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// 通道已关闭，发送关闭帧后退出
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// readPump 读循环：仅消费 Pong 保活；读错误（客户端断开）即退出
func (c *wsClient) readPump(onClose func(*wsClient)) {
	defer onClose(c)

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}
