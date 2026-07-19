package service

import (
	"context"
	"log"
	"time"

	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/store"
)

// MemoryCleanupScheduler 记忆清理调度器
// 定期清理过期的低重要性情景记忆
type MemoryCleanupScheduler struct {
	memoryStore *store.MemoryStore
	cfg         *config.MemoryConfig
	stopCh      chan struct{}
}

// NewMemoryCleanupScheduler 创建记忆清理调度器
func NewMemoryCleanupScheduler(memoryStore *store.MemoryStore, cfg *config.MemoryConfig) *MemoryCleanupScheduler {
	return &MemoryCleanupScheduler{
		memoryStore: memoryStore,
		cfg:         cfg,
		stopCh:      make(chan struct{}),
	}
}

// Start 启动定时清理
func (s *MemoryCleanupScheduler) Start(ctx context.Context) {
	intervalHours := s.cfg.Cleanup.IntervalHours
	if intervalHours <= 0 {
		intervalHours = 6
	}

	log.Printf("MemoryCleanupScheduler: 记忆清理调度器已启动, 间隔=%dh", intervalHours)

	ticker := time.NewTicker(time.Duration(intervalHours) * time.Hour)
	defer ticker.Stop()

	// 启动时立即执行一次
	s.cleanup(ctx)

	for {
		select {
		case <-ticker.C:
			s.cleanup(ctx)
		case <-s.stopCh:
			log.Println("MemoryCleanupScheduler: 记忆清理调度器已停止")
			return
		case <-ctx.Done():
			log.Println("MemoryCleanupScheduler: 上下文已取消，退出")
			return
		}
	}
}

// Stop 停止清理调度器
func (s *MemoryCleanupScheduler) Stop() {
	close(s.stopCh)
}

// cleanup 执行清理逻辑
func (s *MemoryCleanupScheduler) cleanup(ctx context.Context) {
	retentionDays := s.cfg.Episodic.RetentionDays
	if retentionDays <= 0 {
		retentionDays = 90
	}

	beforeTime := time.Now().AddDate(0, 0, -retentionDays)
	log.Printf("MemoryCleanupScheduler: 开始清理过期情景记忆, beforeTime=%s", beforeTime.Format("2006-01-02"))

	if err := s.memoryStore.DeleteExpiredEpisodes(ctx, beforeTime); err != nil {
		log.Printf("MemoryCleanupScheduler: 清理失败: %v", err)
		return
	}

	log.Println("MemoryCleanupScheduler: 清理完成")
}
