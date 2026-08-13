package service

import (
	"context"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/yupi/ai-passage-creator/internal/store"
)

// OrphanRecoveryScheduler 孤儿任务自动恢复调度器
// 定时扫描处于 PROCESSING 状态但长时间无更新的任务，自动触发恢复
type OrphanRecoveryScheduler struct {
	checkpointStore *store.CheckpointStore
	articleSvc      *ArticleService
	redisClient     *redis.Client // [MQ] 全局扫描锁（nil = 不加锁，单实例场景）

	// 配置
	checkInterval time.Duration // 扫描间隔，默认 5 分钟
	orphanTimeout time.Duration // 判定为孤儿任务的超时时间，默认 10 分钟

	stopCh chan struct{}
}

// NewOrphanRecoveryScheduler 创建孤儿任务恢复调度器
func NewOrphanRecoveryScheduler(
	checkpointStore *store.CheckpointStore,
	articleSvc *ArticleService,
) *OrphanRecoveryScheduler {
	return &OrphanRecoveryScheduler{
		checkpointStore: checkpointStore,
		articleSvc:      articleSvc,
		checkInterval:   5 * time.Minute,
		orphanTimeout:   10 * time.Minute,
		stopCh:          make(chan struct{}),
	}
}

// SetRedisClient [MQ] 注入 Redis 客户端（多实例扫描互斥锁；nil 则不加锁）
func (s *OrphanRecoveryScheduler) SetRedisClient(c *redis.Client) {
	s.redisClient = c
}

// tryAcquireScanLock 获取全局扫描锁，防止多实例同时扫描恢复同一批任务
// Redis 未注入或异常时放行（单实例/降级场景），宁可重复扫描也不阻塞恢复
func (s *OrphanRecoveryScheduler) tryAcquireScanLock() bool {
	if s.redisClient == nil {
		return true
	}
	ok, err := s.redisClient.SetNX(context.Background(), "mq:orphan:scan", 1, 5*time.Minute).Result()
	if err != nil {
		log.Printf("孤儿恢复扫描锁获取失败（Redis 异常，直接放行）: %v", err)
		return true
	}
	return ok
}

// Start 启动定时扫描（非阻塞，在 goroutine 中运行）
func (s *OrphanRecoveryScheduler) Start(ctx context.Context) {
	log.Printf("孤儿任务恢复调度器已启动, 扫描间隔=%v, 超时阈值=%v",
		s.checkInterval, s.orphanTimeout)

	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.scanAndRecover()
		case <-s.stopCh:
			log.Println("孤儿任务恢复调度器已停止")
			return
		case <-ctx.Done():
			log.Println("孤儿任务恢复调度器上下文已取消")
			return
		}
	}
}

// ScanNow 服务启动时全量恢复（不加时间过滤）
// 重启后所有 PROCESSING 任务都是孤儿（goroutine 已随进程死亡），无需等超时
func (s *OrphanRecoveryScheduler) ScanNow() {
	if !s.tryAcquireScanLock() {
		log.Println("其他实例正在执行孤儿恢复扫描，跳过本次启动扫描")
		return
	}
	log.Println("服务启动：全量扫描所有 PROCESSING 任务（不限时间）...")

	taskIDs, err := s.checkpointStore.FindAllProcessingTaskIDs()
	if err != nil {
		log.Printf("启动扫描失败: %v", err)
		return
	}

	if len(taskIDs) == 0 {
		log.Println("启动扫描：没有待恢复的任务")
		return
	}

	log.Printf("启动扫描：发现 %d 个待恢复任务，立即恢复", len(taskIDs))

	for _, taskID := range taskIDs {
		log.Printf("启动恢复: %s", taskID)
		if err := s.articleSvc.ResumeTask(taskID, 0, true); err != nil {
			log.Printf("启动恢复失败: taskId=%s, error=%v", taskID, err)
		} else {
			log.Printf("启动恢复成功: %s", taskID)
		}
	}
}

// Stop 停止调度器
func (s *OrphanRecoveryScheduler) Stop() {
	close(s.stopCh)
}

// scanAndRecover 扫描孤儿任务并触发恢复
func (s *OrphanRecoveryScheduler) scanAndRecover() {
	if !s.tryAcquireScanLock() {
		log.Println("其他实例正在执行孤儿恢复扫描，跳过本次")
		return
	}
	since := time.Now().Add(-s.orphanTimeout)

	taskIDs, err := s.checkpointStore.FindOrphanTaskIDs(since)
	if err != nil {
		log.Printf("扫描孤儿任务失败: %v", err)
		return
	}

	if len(taskIDs) == 0 {
		return
	}

	log.Printf("发现 %d 个孤儿任务，开始自动恢复", len(taskIDs))

	for _, taskID := range taskIDs {
		log.Printf("自动恢复孤儿任务: %s", taskID)
		// 注意：ResumeTask 需要 userID 和 isAdmin
		// 孤儿恢复使用 admin 权限绕过用户校验
		if err := s.articleSvc.ResumeTask(taskID, 0, true); err != nil {
			log.Printf("恢复孤儿任务失败: taskId=%s, error=%v", taskID, err)
		}
	}
}
