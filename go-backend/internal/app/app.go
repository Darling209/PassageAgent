package app

import (
	"context"
	"fmt"
	"log"

	"github.com/redis/go-redis/v9"
	"github.com/yupi/ai-passage-creator/internal/agent"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/handler"
	"github.com/yupi/ai-passage-creator/internal/service"
	"github.com/yupi/ai-passage-creator/internal/store"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// App 应用程序
type App struct {
	Config      *config.Config
	DB          *gorm.DB
	RedisClient *redis.Client

	// Handlers
	UserHandler       *handler.UserHandler
	ArticleHandler    *handler.ArticleHandler
	FileHandler       *handler.FileHandler
	HealthHandler     *handler.HealthHandler
	PaymentHandler    *handler.PaymentHandler
	WebhookHandler    *handler.WebhookHandler
	StatisticsHandler *handler.StatisticsHandler
	CheckInHandler    *handler.CheckInHandler

	// Services (用于中间件)
	UserService *service.UserService
}

// New 创建应用实例
func New(cfg *config.Config) (*App, error) {
	// 初始化数据库
	db, err := initDB(cfg)
	if err != nil {
		return nil, fmt.Errorf("init database: %w", err)
	}

	// 初始化 Redis
	redisClient, err := initRedis(cfg)
	if err != nil {
		return nil, fmt.Errorf("init redis: %w", err)
	}

	// 初始化各层
	userStore := store.NewUserStore(db)
	articleStore := store.NewArticleStore(db)
	paymentStore := store.NewPaymentStore(db)
	agentLogStore := store.NewAgentLogStore(db)
	checkpointStore := store.NewCheckpointStore(db)
	referenceFileStore := store.NewReferenceFileStore(db)
	memoryStore := store.NewMemoryStore(db) // [NEW] 记忆存储
	checkInStore := store.NewCheckInStore(db) // [NEW] 签到记录存储

	// 自动迁移签到表
	if err := checkInStore.AutoMigrate(); err != nil {
		log.Printf("签到表迁移失败（非致命）: %v", err)
	} else {
		log.Println("签到表迁移完成")
	}

	// SSE 管理器
	sseManager := common.NewSSEManager()

	// 服务层
	userService := service.NewUserService(userStore)
	quotaService := service.NewQuotaService(userStore)
	checkInService := service.NewCheckInService(db, userStore, checkInStore) // [NEW] 签到服务
	agentLogService := service.NewAgentLogService(agentLogStore)
	statisticsService := service.NewStatisticsService(db, userStore, articleStore, redisClient)

	// COS 服务（判断是否已配置）
	cosEnabled := cfg.COS.Bucket != "" && cfg.COS.SecretID != "" && cfg.COS.SecretKey != ""
	var cosService *service.CosService
	if cosEnabled {
		cosService = service.NewCosService(cfg.COS)
		log.Printf("COS 服务已启用, bucket=%s, region=%s", cfg.COS.Bucket, cfg.COS.Region)
	} else {
		log.Println("COS 服务未配置，图片将使用原始 URL")
	}

	// 初始化所有图片服务
	pexelsService := service.NewPexelsService(cfg)
	iconifyService := service.NewIconifyService(cfg.Iconify)
	mermaidService := service.NewMermaidService(cfg.Mermaid)
	dashScopeImageService := service.NewDashScopeImageService(cfg.DashScopeImage)
	svgDiagramService := service.NewSVGDiagramService(cfg.SVGDiagram, cfg.AI)
	emojiPackService := service.NewEmojiPackService(cfg.EmojiPack)
	picsumService := service.NewPicsumService() // 降级服务

	// 初始化图片服务策略
	imageStrategy := service.NewImageServiceStrategy(cosService, cosEnabled)
	imageStrategy.RegisterService(pexelsService)
	imageStrategy.RegisterService(iconifyService)
	imageStrategy.RegisterService(mermaidService)
	imageStrategy.RegisterService(dashScopeImageService)
	imageStrategy.RegisterService(svgDiagramService)
	imageStrategy.RegisterService(emojiPackService)
	imageStrategy.RegisterService(picsumService) // 注册降级服务

	log.Println("图片服务策略初始化完成，已注册 7 个图片服务（含降级服务）")

	// 联网搜索服务
	webSearchService := service.NewWebSearchService(cfg.WebSearch)
	if webSearchService.IsAvailable() {
		log.Printf("联网搜索服务已启用, maxResults=%d", cfg.WebSearch.MaxResults)
	} else {
		log.Println("联网搜索服务未配置（设置 WEB_SEARCH_API_KEY 启用）")
	}

	// 智能体服务（使用 eino 框架注入 agentLogService）
	agentService, err := service.NewArticleAgentService(cfg, imageStrategy, agentLogService, sseManager, webSearchService)
	if err != nil {
		return nil, fmt.Errorf("init agent service: %w", err)
	}

	// 获取 eino ChatModel 实例（从 agentService 中获取，避免重复初始化）
	chatModel := agentService.GetChatModel()

	// 创建检查点服务
	checkpointService := service.NewCheckpointService(checkpointStore, articleStore)

	// [NEW] 记忆模块初始化（必须在编排器之前）
	memoryCache := store.NewMemoryCache(redisClient)
	memorySvc := service.NewMemoryService(memoryStore, memoryCache)

	// 自动迁移记忆表
	if err := memoryStore.AutoMigrate(); err != nil {
		log.Printf("记忆表迁移失败（非致命）: %v", err)
	} else {
		log.Println("记忆表迁移完成")
	}

	log.Printf("记忆模块初始化完成, enabled=%v", cfg.Memory.Enabled)

	// 创建多智能体编排器（使用 eino 框架）
	orchestrator := agent.NewArticleAgentOrchestrator(
		cfg,
		chatModel,
		agentLogService,
		sseManager,
		imageStrategy,
		webSearchService,
		checkpointService,
		memorySvc, // [NEW]
	)

	log.Printf("智能体编排器初始化完成（eino 框架），启用状态: %v", cfg.Agent.Orchestrator.Enabled)

	// 创建并启动记忆清理调度器
	if cfg.Memory.Enabled {
		memoryCleanup := service.NewMemoryCleanupScheduler(memoryStore, &cfg.Memory)
		go memoryCleanup.Start(context.Background())
		log.Println("记忆清理调度器已启动")
	}

	// 文件管理服务
	fileService := service.NewFileService(cosService, referenceFileStore, &cfg.FileUpload)

	articleService := service.NewArticleService(
		articleStore,
		agentService,
		orchestrator,
		cfg,
		quotaService,
		sseManager,
		checkpointService,
		fileService,
		memorySvc, // [NEW] 记忆服务
	)

	// 创建并启动孤儿任务恢复调度器
	orphanRecovery := service.NewOrphanRecoveryScheduler(checkpointStore, articleService)
	go orphanRecovery.Start(context.Background())
	orphanRecovery.ScanNow() // 服务启动时立即全量扫描一次
	log.Println("孤儿任务恢复调度器已启动")

	// 创建并启动文件清理调度器
	fileCleanup := service.NewFileCleanupScheduler(fileService, referenceFileStore, articleService, &cfg.FileUpload)
	go fileCleanup.Start(context.Background())
	log.Println("文件清理调度器已启动")

	// 支付服务
	paymentService := service.NewPaymentService(&cfg.Stripe, userStore, paymentStore, db)

	// 处理器层
	userHandler := handler.NewUserHandler(userService)
	articleHandler := handler.NewArticleHandler(articleService, userService, agentLogService, sseManager)
	fileHandler := handler.NewFileHandler(fileService, userService, articleService)
	healthHandler := handler.NewHealthHandler()
	paymentHandler := handler.NewPaymentHandler(paymentService)
	webhookHandler := handler.NewWebhookHandler(paymentService)
	statisticsHandler := handler.NewStatisticsHandler(statisticsService)
	checkInHandler := handler.NewCheckInHandler(checkInService) // [NEW] 签到控制器

	return &App{
		Config:            cfg,
		DB:                db,
		RedisClient:       redisClient,
		UserHandler:       userHandler,
		ArticleHandler:    articleHandler,
		FileHandler:       fileHandler,
		HealthHandler:     healthHandler,
		PaymentHandler:    paymentHandler,
		WebhookHandler:    webhookHandler,
		StatisticsHandler: statisticsHandler,
		CheckInHandler:    checkInHandler,
		UserService:       userService,
	}, nil
}

// initDB 初始化数据库
func initDB(cfg *config.Config) (*gorm.DB, error) {
	dsn := cfg.Database.GetDSN()

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Info),
	})
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get database instance: %w", err)
	}

	sqlDB.SetMaxIdleConns(cfg.Database.MaxIdleConns)
	sqlDB.SetMaxOpenConns(cfg.Database.MaxOpenConns)

	log.Println("database connected")
	return db, nil
}

// initRedis 初始化 Redis
func initRedis(cfg *config.Config) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.GetRedisAddr(),
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})

	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}

	log.Println("redis connected")
	return client, nil
}

// Close 关闭资源
func (a *App) Close() error {
	sqlDB, err := a.DB.DB()
	if err != nil {
		return err
	}
	if err := sqlDB.Close(); err != nil {
		return err
	}

	if a.RedisClient != nil {
		if err := a.RedisClient.Close(); err != nil {
			log.Printf("close redis: %v", err)
		}
	}

	return nil
}
