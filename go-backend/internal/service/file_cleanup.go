package service

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/store"
)

// FileCleanupScheduler 文件清理调度器
type FileCleanupScheduler struct {
	fileService *FileService
	store       *store.ReferenceFileStore
	articleSvc  *ArticleService
	cfg         *config.FileUploadConfig
	interval    time.Duration
}

// NewFileCleanupScheduler 创建清理调度器
func NewFileCleanupScheduler(
	fileService *FileService,
	store *store.ReferenceFileStore,
	articleSvc *ArticleService,
	cfg *config.FileUploadConfig,
) *FileCleanupScheduler {
	return &FileCleanupScheduler{
		fileService: fileService,
		store:       store,
		articleSvc:  articleSvc,
		cfg:         cfg,
		interval:    time.Duration(cfg.CleanupIntervalMin) * time.Minute,
	}
}

// Start 启动定时清理任务
func (s *FileCleanupScheduler) Start(ctx context.Context) {
	log.Printf("文件清理调度器已启动, 间隔=%v", s.interval)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.runCleanup(ctx)
		case <-ctx.Done():
			log.Println("文件清理调度器已停止")
			return
		}
	}
}

// runCleanup 执行一次清理
func (s *FileCleanupScheduler) runCleanup(ctx context.Context) {
	log.Println("开始执行文件清理任务...")
	now := time.Now()

	// 1. 清理 COMPLETED 超过期限的文件
	completeThreshold := now.Add(-time.Duration(s.cfg.ExpireAfterComplete) * time.Hour)
	s.cleanupForTaskStatus(model.StatusCompleted, completeThreshold)

	// 2. 清理 FAILED 超过期限的文件
	failedThreshold := now.Add(-time.Duration(s.cfg.ExpireAfterFailed) * time.Hour)
	s.cleanupForTaskStatus(model.StatusFailed, failedThreshold)

	// 3. 清理 PENDING 超时的文件
	pendingThreshold := now.Add(-time.Duration(s.cfg.ExpireAfterPending) * time.Minute)
	files, err := s.store.FindStalePending(pendingThreshold)
	if err != nil {
		log.Printf("查询 PENDING 超时文件失败: %v", err)
	} else {
		for _, f := range files {
			s.expireFile(&f)
		}
	}

	// 4. 清理 EXPIRED 超过保留期的 DB 记录
	expiredThreshold := now.Add(-time.Duration(s.cfg.ExpiredDBRetainDays) * 24 * time.Hour)
	expiredFiles, err := s.store.FindExpired(expiredThreshold)
	if err != nil {
		log.Printf("查询过期文件失败: %v", err)
	} else {
		for _, f := range expiredFiles {
			if err := s.store.DeleteByFileID(f.FileID); err != nil {
				log.Printf("删除过期文件记录失败 [%s]: %v", f.FileID, err)
			}
		}
	}

	log.Println("文件清理任务完成")
}

// cleanupForTaskStatus 清理指定状态任务关联的文件
func (s *FileCleanupScheduler) cleanupForTaskStatus(taskStatus string, beforeTime time.Time) {
	files, err := s.store.FindInUseByTaskStatus(taskStatus, beforeTime)
	if err != nil {
		log.Printf("查询 %s 状态文件失败: %v", taskStatus, err)
		return
	}

	for _, f := range files {
		s.expireFile(&f)
	}
}

// expireFile 标记文件过期并删除 COS 对象
func (s *FileCleanupScheduler) expireFile(f *model.ReferenceFile) {
	// 删除 COS 文件
	if s.fileService != nil && !s.fileService.localMode && s.fileService.cosService != nil {
		// 从 COS URL 中提取对象路径
		cosPath := extractCosPath(f.CosURL, s.fileService.cosService.config.Bucket, s.fileService.cosService.config.Region)
		if cosPath != "" {
			if err := s.fileService.cosService.DeleteObject(cosPath); err != nil {
				log.Printf("删除 COS 文件失败 [%s]: %v", f.FileID, err)
			}
		}
	}

	// 标记为 EXPIRED
	if err := s.store.UpdateStatus(f.FileID, model.FileStatusExpired); err != nil {
		log.Printf("标记文件过期失败 [%s]: %v", f.FileID, err)
	} else {
		log.Printf("文件已标记过期: %s (%s)", f.FileID, f.FileName)
	}
}

// extractCosPath 从 COS URL 中提取对象路径
func extractCosPath(cosURL, bucket, region string) string {
	prefix := "https://" + bucket + ".cos." + region + ".myqcloud.com/"
	if strings.HasPrefix(cosURL, prefix) {
		return strings.TrimPrefix(cosURL, prefix)
	}
	return ""
}
