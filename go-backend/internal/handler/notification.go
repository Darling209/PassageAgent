package handler

import (
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// NotificationHandler 站内通知控制器（[MQ] 通知中心 + WS 实时推送）
type NotificationHandler struct {
	notificationSvc *service.NotificationService
	userSvc         *service.UserService
	hub             *common.NotificationHub
}

// NewNotificationHandler 创建通知控制器
func NewNotificationHandler(notificationSvc *service.NotificationService, userSvc *service.UserService, hub *common.NotificationHub) *NotificationHandler {
	return &NotificationHandler{notificationSvc: notificationSvc, userSvc: userSvc, hub: hub}
}

// markReadRequest 标记已读请求体
type markReadRequest struct {
	IDs []int64 `json:"ids" binding:"required,min=1"`
}

// getLoginUser 从上下文获取登录用户（复用签到控制器的写法）
func getLoginUser(c *gin.Context) (*model.User, bool) {
	user, exists := c.Get("loginUser")
	if !exists {
		return nil, false
	}
	return user.(*model.User), true
}

// List 分页查询通知列表
// GET /api/notification/list?pageNum=&pageSize=
func (h *NotificationHandler) List(c *gin.Context) {
	loginUser, ok := getLoginUser(c)
	if !ok {
		c.JSON(http.StatusOK, common.Error(common.ErrNoAuth))
		return
	}

	pageNum, _ := strconv.ParseInt(c.DefaultQuery("pageNum", "1"), 10, 64)
	pageSize, _ := strconv.ParseInt(c.DefaultQuery("pageSize", "10"), 10, 64)

	result, err := h.notificationSvc.List(loginUser.ID, pageNum, pageSize)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, common.Success(result))
}

// UnreadCount 未读通知数
// GET /api/notification/unread-count
func (h *NotificationHandler) UnreadCount(c *gin.Context) {
	loginUser, ok := getLoginUser(c)
	if !ok {
		c.JSON(http.StatusOK, common.Error(common.ErrNoAuth))
		return
	}

	count, err := h.notificationSvc.UnreadCount(loginUser.ID)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, common.Success(map[string]interface{}{"count": count}))
}

// MarkRead 标记已读
// POST /api/notification/read  body: {"ids":[...]}
func (h *NotificationHandler) MarkRead(c *gin.Context) {
	loginUser, ok := getLoginUser(c)
	if !ok {
		c.JSON(http.StatusOK, common.Error(common.ErrNoAuth))
		return
	}

	var req markReadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("参数错误")))
		return
	}

	if err := h.notificationSvc.MarkRead(loginUser.ID, req.IDs); err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, common.Success(true))
}

// MarkAllRead 全部标记已读
// POST /api/notification/read-all
func (h *NotificationHandler) MarkAllRead(c *gin.Context) {
	loginUser, ok := getLoginUser(c)
	if !ok {
		c.JSON(http.StatusOK, common.Error(common.ErrNoAuth))
		return
	}

	if err := h.notificationSvc.MarkAllRead(loginUser.ID); err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, common.Success(true))
}

// WSNotify WebSocket 实时通知推送
// GET /api/ws/notify（session 鉴权在 handler 内完成，不挂 userAuth 中间件——参照 SSE GetProgress）
func (h *NotificationHandler) WSNotify(c *gin.Context) {
	// 会话鉴权
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		c.JSON(http.StatusUnauthorized, common.Error(common.ErrNotLogin))
		return
	}

	// 升级为 WebSocket（鉴权已过，允许跨域来源）
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return true
		},
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("[WS] 升级 WebSocket 失败, userId=%d, err=%v", user.ID, err)
		return
	}

	if !h.hub.Add(user.ID, conn) {
		// 超过单用户最大连接数，发 close 帧后断开
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "too many connections"),
			time.Now().Add(time.Second))
		_ = conn.Close()
		return
	}
	log.Printf("[WS] 通知连接已建立, userId=%d", user.ID)
}
