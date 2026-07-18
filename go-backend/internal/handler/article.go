package handler

import (
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// ArticleHandler 文章处理器
type ArticleHandler struct {
	svc             *service.ArticleService
	userSvc         *service.UserService
	agentLogService *service.AgentLogService
	sseManager      *common.SSEManager
}

// NewArticleHandler 创建文章处理器
func NewArticleHandler(svc *service.ArticleService, userSvc *service.UserService, agentLogService *service.AgentLogService, sseManager *common.SSEManager) *ArticleHandler {
	return &ArticleHandler{
		svc:             svc,
		userSvc:         userSvc,
		agentLogService: agentLogService,
		sseManager:      sseManager,
	}
}

// Create 创建文章任务（支持 multipart/form-data 和 JSON 双模式）
func (h *ArticleHandler) Create(c *gin.Context) {
	contentType := c.GetHeader("Content-Type")

	var topic, style string
	var enabledImageMethods []string
	var fileHeaders []*multipart.FileHeader

	if strings.HasPrefix(contentType, "multipart/form-data") {
		// ====== 多模态模式：multipart 表单 ======

		// 1. 解析表单字段
		topic = c.PostForm("topic")
		style = c.PostForm("style")
		methodsStr := c.PostForm("enabledImageMethods")

		if methodsStr != "" {
			if err := json.Unmarshal([]byte(methodsStr), &enabledImageMethods); err != nil {
				c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("enabledImageMethods 格式错误")))
				return
			}
		}

		// 2. 获取上传的文件
		form, err := c.MultipartForm()
		if err != nil {
			c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("文件解析失败: "+err.Error())))
			return
		}
		fileHeaders = form.File["files"]

		// 3. 校验 topic
		if topic == "" {
			c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("选题不能为空")))
			return
		}

		// 4. 校验风格参数
		if !common.IsValidArticleStyle(style) {
			c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("无效的文章风格")))
			return
		}

		// 5. 获取当前用户
		session := sessions.Default(c)
		user, err := h.userSvc.GetLoginUser(session)
		if err != nil {
			handleError(c, err)
			return
		}

		// 6. 创建文章任务（包含参考文件处理）
		taskID, err := h.svc.CreateWithFiles(user, topic, style, enabledImageMethods, fileHeaders)
		if err != nil {
			handleError(c, err)
			return
		}

		c.JSON(http.StatusOK, common.Success(taskID))

	} else {
		// ====== 纯文本模式（向后兼容）：JSON ======
		var req model.CreateArticleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusOK, common.Error(common.ErrParams))
			return
		}

		if !common.IsValidArticleStyle(req.Style) {
			c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("无效的文章风格")))
			return
		}

		session := sessions.Default(c)
		user, err := h.userSvc.GetLoginUser(session)
		if err != nil {
			handleError(c, err)
			return
		}

		taskID, err := h.svc.Create(user, &req)
		if err != nil {
			handleError(c, err)
			return
		}

		c.JSON(http.StatusOK, common.Success(taskID))
	}
}

// GetProgress SSE 获取生成进度
func (h *ArticleHandler) GetProgress(c *gin.Context) {
	taskID := c.Param("taskId")
	if taskID == "" {
		c.JSON(http.StatusBadRequest, common.Error(common.ErrParams.WithMessage("任务ID不能为空")))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		c.JSON(http.StatusUnauthorized, common.Error(common.ErrNotLogin))
		return
	}

	// 校验权限（检查任务是否存在以及用户是否有权限访问）
	isAdmin := user.UserRole == common.AdminRole
	_, err = h.svc.GetByTaskID(taskID, user.ID, isAdmin)
	if err != nil {
		c.JSON(http.StatusForbidden, common.Error(err.(*common.AppError)))
		return
	}

	// 设置 SSE 响应头
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Header("Access-Control-Allow-Origin", "http://localhost:5173")
	c.Header("Access-Control-Allow-Credentials", "true")

	// 注册 SSE 客户端
	messageChan := h.sseManager.Register(taskID)
	defer h.sseManager.Unregister(taskID)

	// 流式推送
	c.Stream(func(w io.Writer) bool {
		select {
		case msg, ok := <-messageChan:
			if !ok {
				return false
			}
			c.SSEvent("message", msg)
			c.Writer.Flush()
			return true
		case <-c.Request.Context().Done():
			// 客户端断开连接
			return false
		case <-time.After(30 * time.Minute):
			// 超时
			return false
		}
	})
}

// Get 获取文章详情
func (h *ArticleHandler) Get(c *gin.Context) {
	taskID := c.Param("taskId")
	if taskID == "" {
		c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("任务ID不能为空")))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	// 判断是否管理员
	isAdmin := user.UserRole == common.AdminRole

	// 获取文章
	article, err := h.svc.GetByTaskID(taskID, user.ID, isAdmin)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(article))
}

// List 分页查询文章列表
func (h *ArticleHandler) List(c *gin.Context) {
	var req model.QueryArticleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	// 判断是否管理员
	isAdmin := user.UserRole == common.AdminRole

	// 查询文章列表
	page, err := h.svc.ListByPage(&req, user.ID, isAdmin)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(page))
}

// Delete 删除文章
func (h *ArticleHandler) Delete(c *gin.Context) {
	var req model.DeleteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	// 判断是否管理员
	isAdmin := user.UserRole == common.AdminRole

	// 删除文章
	if err := h.svc.Delete(req.ID, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(true))
}

// ConfirmTitle 确认标题并输入补充描述
func (h *ArticleHandler) ConfirmTitle(c *gin.Context) {
	var req model.ConfirmTitleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	// 判断是否管理员
	isAdmin := user.UserRole == common.AdminRole

	// 确认标题
	if err := h.svc.ConfirmTitle(req.TaskID, req.SelectedMainTitle, req.SelectedSubTitle, req.UserDescription, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(nil))
}

// ConfirmOutline 确认大纲
func (h *ArticleHandler) ConfirmOutline(c *gin.Context) {
	var req model.ConfirmOutlineRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	// 判断是否管理员
	isAdmin := user.UserRole == common.AdminRole

	// 确认大纲
	if err := h.svc.ConfirmOutline(req.TaskID, req.Outline, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(nil))
}

// AiModifyOutline AI 修改大纲
func (h *ArticleHandler) AiModifyOutline(c *gin.Context) {
	var req model.AiModifyOutlineRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	// 判断是否管理员
	isAdmin := user.UserRole == common.AdminRole

	// AI 修改大纲
	modifiedOutline, err := h.svc.AiModifyOutline(req.TaskID, req.ModifySuggestion, user, isAdmin)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(modifiedOutline))
}

// Resume 恢复任务（断点续传）
func (h *ArticleHandler) Resume(c *gin.Context) {
	taskID := c.Param("taskId")
	if taskID == "" {
		c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("任务ID不能为空")))
		return
	}

	// 获取当前用户
	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	// 判断是否管理员
	isAdmin := user.UserRole == common.AdminRole

	// 调用 ResumeTask
	if err := h.svc.ResumeTask(taskID, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(map[string]interface{}{
		"taskId":  taskID,
		"message": "任务恢复已触发，请通过 SSE 监听进度",
	}))
}

// GetExecutionLogs 获取任务执行日志
func (h *ArticleHandler) GetExecutionLogs(c *gin.Context) {
	taskID := c.Param("taskId")
	if taskID == "" {
		c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("任务ID不能为空")))
		return
	}

	// 获取执行统计
	stats, err := h.agentLogService.GetExecutionStats(taskID)
	if err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrSystem.WithMessage("获取执行日志失败: "+err.Error())))
		return
	}

	c.JSON(http.StatusOK, common.Success(stats))
}

// RegenerateChapter 章节重生成
func (h *ArticleHandler) RegenerateChapter(c *gin.Context) {
	var req model.RegenerateChapterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	isAdmin := user.UserRole == common.AdminRole

	if err := h.svc.RegenerateChapter(req.TaskID, req.SectionIndex, req.SupplementInfo, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(map[string]interface{}{
		"taskId":  req.TaskID,
		"message": "章节重生成已触发，请通过 SSE 监听进度",
	}))
}

// RegenerateFull 全文重生成
func (h *ArticleHandler) RegenerateFull(c *gin.Context) {
	var req model.RegenerateFullRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	isAdmin := user.UserRole == common.AdminRole

	if err := h.svc.RegenerateFull(req.TaskID, req.SupplementInfo, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(map[string]interface{}{
		"taskId":  req.TaskID,
		"message": "全文重生成已触发，请通过 SSE 监听进度",
	}))
}

// SaveChapterContent 保存章节重生成内容
func (h *ArticleHandler) SaveChapterContent(c *gin.Context) {
	var req model.SaveChapterContentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, common.Error(common.ErrParams))
		return
	}

	session := sessions.Default(c)
	user, err := h.userSvc.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	isAdmin := user.UserRole == common.AdminRole

	if err := h.svc.SaveChapterContent(req.TaskID, req.SectionIndex, req.Content, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(nil))
}
