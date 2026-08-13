package app

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/yupi/ai-passage-creator/internal/agent"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/handler"
	"github.com/yupi/ai-passage-creator/internal/mq"
	"github.com/yupi/ai-passage-creator/internal/service"
	"github.com/yupi/ai-passage-creator/internal/store"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// App 应用程序
type App struct {
	Config          *config.Config
	DB              *gorm.DB
	RedisClient     *redis.Client
	MQClient        *mq.Client             // [MQ] nil = 未启用或连接失败（降级模式）
	NotificationHub *common.NotificationHub // [MQ] WS 通知 Hub（优雅关闭时 CloseAll）

	// [MQ] 消费者生命周期：Close() 时 cancel → 等 in-flight 执行完（最长 30s）
	ctx    context.Context
	cancel context.CancelFunc
	mqWg   *sync.WaitGroup

	// Handlers
	UserHandler       *handler.UserHandler
	ArticleHandler    *handler.ArticleHandler
	FileHandler       *handler.FileHandler
	HealthHandler     *handler.HealthHandler
	PaymentHandler    *handler.PaymentHandler
	WebhookHandler    *handler.WebhookHandler
	StatisticsHandler *handler.StatisticsHandler
	CheckInHandler    *handler.CheckInHandler
	NotificationHandler *handler.NotificationHandler // [MQ] 通知中心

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
	notificationStore := store.NewNotificationStore(db) // [MQ] 站内通知存储

	// 自动迁移签到表
	if err := checkInStore.AutoMigrate(); err != nil {
		log.Printf("签到表迁移失败（非致命）: %v", err)
	} else {
		log.Println("签到表迁移完成")
	}

	// 自动迁移通知表
	if err := notificationStore.AutoMigrate(); err != nil {
		log.Printf("通知表迁移失败（非致命）: %v", err)
	} else {
		log.Println("通知表迁移完成")
	}

	// SSE 管理器
	sseManager := common.NewSSEManager()

	// [MQ] WS 通知 Hub（优雅关闭时 CloseAll）
	notificationHub := common.NewNotificationHub()

	// 服务层
	userService := service.NewUserService(userStore)
	quotaService := service.NewQuotaService(userStore)
	checkInService := service.NewCheckInService(db, userStore, checkInStore) // [NEW] 签到服务
	notificationService := service.NewNotificationService(notificationStore) // [MQ] 站内通知服务
	notificationService.SetHub(notificationHub) // [WS] 实时推送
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

	// [MQ] RabbitMQ 客户端（enabled 且连接成功 → 装配任务队列；否则降级为裸 goroutine 直接执行）
	var mqClient *mq.Client
	var taskPublisher *mq.Publisher
	if cfg.RabbitMQ.Enabled {
		mqClient = mq.NewClient(cfg.RabbitMQ)
		if err := mqClient.Connect(); err != nil {
			log.Printf("[MQ] RabbitMQ 连接失败，任务队列降级为直连执行: %v", err)
			mqClient = nil
		} else {
			taskPublisher = mq.NewPublisher(mqClient, mq.TaskTopologyConfig{
				TaskExchange:  cfg.RabbitMQ.TaskExchange,
				EventExchange: cfg.RabbitMQ.EventExchange,
			})
		}
	} else {
		log.Println("[MQ] RabbitMQ 未启用（rabbitmq.enabled=false），任务降级为直连执行")
	}

	// [MQ] 事件出口装配：MQ 可用 → 事件总线（发布失败降级直连通知服务）；
	// MQ 不可用 → 直连通知服务（同步落库 + 实时推送），事件不丢
	var eventSink mq.EventSink
	if mqClient != nil {
		eventSink = mq.NewFallbackEventSink(
			mq.NewMQEventSink(taskPublisher),
			mq.NewDirectEventSink(notificationService.HandleEvent),
		)
	} else {
		eventSink = mq.NewDirectEventSink(notificationService.HandleEvent)
	}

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

	// [MQ] 注入任务发布器（nil = MQ 不可用，dispatchTask 内部降级）与恢复锁
	articleService.SetTaskPublisher(taskPublisher)
	articleService.SetEventSink(eventSink)
	articleService.SetRedisClient(redisClient)
	articleService.SetStatsInvalidator(statisticsService.InvalidateCache) // [MQ] 任务终态 → 统计缓存失效

	// 创建并启动孤儿任务恢复调度器
	orphanRecovery := service.NewOrphanRecoveryScheduler(checkpointStore, articleService)
	orphanRecovery.SetRedisClient(redisClient) // [MQ] 多实例扫描互斥锁
	go orphanRecovery.Start(context.Background())
	orphanRecovery.ScanNow() // 服务启动时立即全量扫描一次
	log.Println("孤儿任务恢复调度器已启动")

	// [MQ] 应用级上下文：优雅关闭时 cancel，消费者停止领取新消息（置于所有 error 返回之后，避免泄漏）
	appCtx, appCancel := context.WithCancel(context.Background())

	// [MQ] 启动消费者（worker 池并发消费任务 + 单 worker 消费事件；goroutine 计入 mqWg，
	// 优雅关闭时 cancel 后等待 in-flight 执行完成；MQ 不可用时跳过，任务/事件走直连降级）
	mqWg := &sync.WaitGroup{}
	if mqClient != nil {
		mqWg.Add(1)
		go func() {
			defer mqWg.Done()
			taskConsumer := mq.NewTaskConsumer(mqClient, cfg.RabbitMQ, articleService.TaskHandler(), cfg.RabbitMQ.TaskWorkers)
			_ = taskConsumer.Start(appCtx)
		}()

		mqWg.Add(1)
		go func() {
			defer mqWg.Done()
			eventConsumer := mq.NewEventConsumer(mqClient, cfg.RabbitMQ, notificationService.HandleEvent)
			_ = eventConsumer.Start(appCtx)
		}()
	}

	// 创建并启动文件清理调度器
	fileCleanup := service.NewFileCleanupScheduler(fileService, referenceFileStore, articleService, &cfg.FileUpload)
	go fileCleanup.Start(context.Background())
	log.Println("文件清理调度器已启动")

	// 支付服务
	paymentService := service.NewPaymentService(&cfg.Stripe, userStore, paymentStore, db)
	paymentService.SetEventSink(eventSink)               // [MQ] 支付成功事件
	paymentService.SetStatsInvalidator(statisticsService.InvalidateCache) // [MQ] 支付成功 → 统计缓存失效
	checkInService.SetEventSink(eventSink)               // [MQ] 签到事件
	checkInService.SetStatsInvalidator(statisticsService.InvalidateCache) // [MQ] 签到成功 → 统计缓存失效

	// 处理器层
	userHandler := handler.NewUserHandler(userService)
	articleHandler := handler.NewArticleHandler(articleService, userService, agentLogService, sseManager)
	fileHandler := handler.NewFileHandler(fileService, userService, articleService)
	healthHandler := handler.NewHealthHandler()
	paymentHandler := handler.NewPaymentHandler(paymentService)
	webhookHandler := handler.NewWebhookHandler(paymentService)
	statisticsHandler := handler.NewStatisticsHandler(statisticsService)
	checkInHandler := handler.NewCheckInHandler(checkInService) // [NEW] 签到控制器
	notificationHandler := handler.NewNotificationHandler(notificationService, userService, notificationHub) // [MQ] 通知控制器

	return &App{
		Config:            cfg,
		DB:                db,
		RedisClient:       redisClient,
		MQClient:          mqClient,
		NotificationHub:   notificationHub,
		UserHandler:       userHandler,
		ArticleHandler:    articleHandler,
		FileHandler:       fileHandler,
		HealthHandler:     healthHandler,
		PaymentHandler:    paymentHandler,
		WebhookHandler:    webhookHandler,
		StatisticsHandler: statisticsHandler,
		CheckInHandler:    checkInHandler,
		NotificationHandler: notificationHandler,
		UserService:       userService,
		ctx:               appCtx,
		cancel:            appCancel,
		mqWg:              mqWg,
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

// Close 关闭资源（幂等，可安全重复调用）
func (a *App) Close() error {
	// [MQ] 停止消费者领取新消息，等待 in-flight 任务执行完成（最长 30s）
	if a.cancel != nil {
		a.cancel()
	}
	waitDone := make(chan struct{})
	go func() {
		if a.mqWg != nil {
			a.mqWg.Wait()
		}
		close(waitDone)
	}()
	select {
	case <-waitDone:
		log.Println("[MQ] 消费者已全部退出")
	case <-time.After(30 * time.Second):
		log.Println("[MQ] 等待消费者退出超时（30s），强制关闭连接（未确认消息将重新投递）")
	}

	// [MQ] 关闭 WS 通知连接（发送 close 帧，客户端触发重连逻辑）
	if a.NotificationHub != nil {
		a.NotificationHub.CloseAll()
	}

	// [MQ] 关闭 RabbitMQ 连接（幂等）
	if a.MQClient != nil {
		a.MQClient.Close()
	}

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
