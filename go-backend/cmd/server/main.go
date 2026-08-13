package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	docs "github.com/yupi/ai-passage-creator/docs"
	"github.com/yupi/ai-passage-creator/internal/app"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/middleware"
)

// @title AI Passage Creator API
// @version 1.0
// @description Go backend API 文档
// @BasePath /api
func main() {
	// 加载配置
	cfg, err := config.LoadConfig("config.yaml")
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	// 初始化应用
	application, err := app.New(cfg)
	if err != nil {
		log.Fatalf("init app: %v", err)
	}

	// 创建路由器
	r := gin.Default()
	docs.SwaggerInfo.Host = fmt.Sprintf("localhost:%d", cfg.Server.Port)
	docs.SwaggerInfo.BasePath = cfg.Server.ContextPath
	docs.SwaggerInfo.Schemes = []string{"http"}

	// 全局中间件
	r.Use(middleware.CORS())

	// 配置 Session
	if err := middleware.SetupSession(r, cfg); err != nil {
		log.Fatalf("setup session: %v", err)
	}

	// 注册路由
	api := r.Group(cfg.Server.ContextPath)
	{
		// OpenAPI 文档
		api.GET("/v3/api-docs", func(c *gin.Context) {
			c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(docs.SwaggerInfo.ReadDoc()))
		})
		api.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler, ginSwagger.URL(fmt.Sprintf("%s/v3/api-docs", cfg.Server.ContextPath))))

		// 健康检查
		api.GET("/health", application.HealthHandler.Check)

		// 用户路由
		user := api.Group("/user")
		{
			// 无需登录
			user.POST("/register", application.UserHandler.Register)
			user.POST("/login", application.UserHandler.Login)

			// 需要登录
			user.GET("/get/login", application.UserHandler.GetLoginUser)
			user.POST("/logout", application.UserHandler.Logout)
			user.GET("/get/vo", application.UserHandler.GetVO)

			// 需要管理员权限
			adminAuth := middleware.AuthCheck(application.UserService, common.AdminRole)
			user.POST("/add", adminAuth, application.UserHandler.Add)
			user.GET("/get", adminAuth, application.UserHandler.Get)
			user.POST("/delete", adminAuth, application.UserHandler.Delete)
			user.POST("/update", adminAuth, application.UserHandler.Update)
			user.POST("/list/page/vo", adminAuth, application.UserHandler.ListPageVO)
		}

		// 文章路由
		userAuth := middleware.AuthCheck(application.UserService, common.UserRole)
		article := api.Group("/article")
		{
			article.POST("/create", userAuth, application.ArticleHandler.Create)
			article.POST("/confirm-title", userAuth, application.ArticleHandler.ConfirmTitle)
			article.POST("/confirm-outline", userAuth, application.ArticleHandler.ConfirmOutline)
			article.POST("/ai-modify-outline", userAuth, application.ArticleHandler.AiModifyOutline)
			article.POST("/:taskId/resume", userAuth, application.ArticleHandler.Resume)
			article.GET("/progress/:taskId", application.ArticleHandler.GetProgress)
			article.GET("/execution-logs/:taskId", application.ArticleHandler.GetExecutionLogs)
			article.GET("/:taskId", userAuth, application.ArticleHandler.Get)
			article.GET("/:taskId/files", userAuth, application.FileHandler.ListByTask)
			article.POST("/list", userAuth, application.ArticleHandler.List)
			article.POST("/delete", userAuth, application.ArticleHandler.Delete)
			article.POST("/regenerate-chapter", userAuth, application.ArticleHandler.RegenerateChapter)
			article.POST("/regenerate-full", userAuth, application.ArticleHandler.RegenerateFull)
			article.POST("/save-chapter", userAuth, application.ArticleHandler.SaveChapterContent)
		}

		// 签到路由（需要登录，复用 userAuth）
		checkIn := api.Group("/check-in")
		checkIn.Use(userAuth)
		{
			checkIn.POST("", application.CheckInHandler.CheckIn)
			checkIn.GET("/status", application.CheckInHandler.GetStatus)
		}

		// 站内通知路由（需要登录，复用 userAuth）[MQ]
		notification := api.Group("/notification")
		notification.Use(userAuth)
		{
			notification.GET("/list", application.NotificationHandler.List)
			notification.GET("/unread-count", application.NotificationHandler.UnreadCount)
			notification.POST("/read", application.NotificationHandler.MarkRead)
			notification.POST("/read-all", application.NotificationHandler.MarkAllRead)
		}

		// WebSocket 实时通知（session 鉴权在 handler 内完成，不挂 userAuth）[MQ]
		api.GET("/ws/notify", application.NotificationHandler.WSNotify)

		// 文件路由（需要登录）
		file := api.Group("/file")
		file.Use(userAuth)
		{
			file.GET("/:fileId", application.FileHandler.Get)
			file.DELETE("/:fileId", application.FileHandler.Delete)
		}

		// 支付路由（需要登录）
		payment := api.Group("/payment")
		payment.Use(userAuth)
		{
			payment.POST("/create-vip-session", application.PaymentHandler.CreateVipSession)
			payment.POST("/refund", application.PaymentHandler.Refund)
			payment.GET("/records", application.PaymentHandler.GetRecords)
		}

		// Webhook 路由（不需要认证）
		webhook := api.Group("/webhook")
		{
			webhook.POST("/stripe", application.WebhookHandler.HandleStripeWebhook)
		}

		// 统计路由（仅管理员）
		adminAuth := middleware.AuthCheck(application.UserService, common.AdminRole)
		statistics := api.Group("/statistics")
		statistics.Use(adminAuth)
		{
			statistics.GET("/overview", application.StatisticsHandler.GetStatistics)
		}
	}

	// 启动服务器（http.Server 支持优雅关闭：停止接新请求 → 等待存量连接 → 释放资源）
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}
	go func() {
		log.Printf("server starting at http://localhost%s%s", addr, cfg.Server.ContextPath)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("start server: %v", err)
		}
	}()

	// 等待中断信号（Ctrl+C / kill），优雅关闭
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("收到退出信号，开始优雅关闭...")

	// 1. 关闭 HTTP（含 SSE/WS 存量连接，最长 30s）
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP 服务关闭异常: %v", err)
	}
	log.Println("HTTP 服务已关闭")

	// 2. 停止 MQ 消费者并等待 in-flight（30s 超时），关闭 MQ/WS/DB/Redis
	if err := application.Close(); err != nil {
		log.Printf("资源关闭异常: %v", err)
	}
	log.Println("资源已释放，进程退出")
}
