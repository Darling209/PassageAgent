package handler

import (
	"net/http"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// FileHandler 文件处理器
type FileHandler struct {
	fileService *service.FileService
	userService *service.UserService
	articleSvc  *service.ArticleService
}

// NewFileHandler 创建文件处理器
func NewFileHandler(fileService *service.FileService, userService *service.UserService, articleSvc *service.ArticleService) *FileHandler {
	return &FileHandler{
		fileService: fileService,
		userService: userService,
		articleSvc:  articleSvc,
	}
}

// Get 获取文件信息
func (h *FileHandler) Get(c *gin.Context) {
	fileID := c.Param("fileId")
	if fileID == "" {
		c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("文件ID不能为空")))
		return
	}

	session := sessions.Default(c)
	user, err := h.userService.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	isAdmin := user.UserRole == common.AdminRole
	file, err := h.fileService.GetFileInfo(fileID, user.ID, isAdmin)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(file))
}

// Delete 删除文件
func (h *FileHandler) Delete(c *gin.Context) {
	fileID := c.Param("fileId")
	if fileID == "" {
		c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("文件ID不能为空")))
		return
	}

	session := sessions.Default(c)
	user, err := h.userService.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	isAdmin := user.UserRole == common.AdminRole
	if err := h.fileService.DeleteFile(fileID, user.ID, isAdmin); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(true))
}

// ListByTask 获取任务关联的文件列表
func (h *FileHandler) ListByTask(c *gin.Context) {
	taskID := c.Param("taskId")
	if taskID == "" {
		c.JSON(http.StatusOK, common.Error(common.ErrParams.WithMessage("任务ID不能为空")))
		return
	}

	session := sessions.Default(c)
	user, err := h.userService.GetLoginUser(session)
	if err != nil {
		handleError(c, err)
		return
	}

	isAdmin := user.UserRole == common.AdminRole
	files, err := h.fileService.ListTaskFiles(taskID, user.ID, isAdmin)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, common.Success(map[string]interface{}{
		"files": files,
	}))
}
