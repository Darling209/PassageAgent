package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// CheckInHandler 签到控制器
type CheckInHandler struct {
	checkInSvc *service.CheckInService
}

// NewCheckInHandler 创建签到控制器
func NewCheckInHandler(checkInSvc *service.CheckInService) *CheckInHandler {
	return &CheckInHandler{checkInSvc: checkInSvc}
}

// CheckIn 每日签到
// POST /api/check-in
func (h *CheckInHandler) CheckIn(c *gin.Context) {
	// 获取登录用户
	user, exists := c.Get("loginUser")
	if !exists {
		c.JSON(http.StatusOK, common.Error(common.ErrNoAuth))
		return
	}
	loginUser := user.(*model.User)

	vo, err := h.checkInSvc.CheckIn(loginUser)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(vo))
}

// GetStatus 获取今日签到状态
// GET /api/check-in/status
func (h *CheckInHandler) GetStatus(c *gin.Context) {
	// 获取登录用户
	user, exists := c.Get("loginUser")
	if !exists {
		c.JSON(http.StatusOK, common.Error(common.ErrNoAuth))
		return
	}
	loginUser := user.(*model.User)

	vo, err := h.checkInSvc.GetStatus(loginUser)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(vo))
}
