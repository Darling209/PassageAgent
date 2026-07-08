package model

import (
	"fmt"
	"time"
)

// ArticleCheckpoint 文章生成检查点
// 每个检查点记录一个原子步骤的中间结果，用于中断恢复
type ArticleCheckpoint struct {
	ID             int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	TaskID         string    `gorm:"column:taskId;type:varchar(64);not null;uniqueIndex:uk_task_checkpoint" json:"taskId"`
	CheckpointKey  string    `gorm:"column:checkpointKey;type:varchar(128);not null;uniqueIndex:uk_task_checkpoint" json:"checkpointKey"`
	CheckpointData *string   `gorm:"column:checkpointData;type:json" json:"checkpointData"`
	Status         string    `gorm:"column:status;type:varchar(20);default:PENDING" json:"status"`
	RetryCount     int       `gorm:"column:retryCount;default:0" json:"retryCount"`
	ErrorMessage   *string   `gorm:"column:errorMessage;type:text" json:"errorMessage"`
	CreateTime     time.Time `gorm:"column:createTime;autoCreateTime" json:"createTime"`
	UpdateTime     time.Time `gorm:"column:updateTime;autoUpdateTime" json:"updateTime"`
}

func (ArticleCheckpoint) TableName() string {
	return "article_checkpoint"
}

// 检查点 Key 常量
const (
	// Phase 1: 标题方案生成完成
	CheckpointTitleOptions = "PHASE1_TITLE_OPTIONS"

	// Phase 2: 大纲生成完成
	CheckpointOutline = "PHASE2_OUTLINE"

	// Phase 3: 联网搜索完成
	CheckpointSearch = "PHASE3_SEARCH"

	// Phase 3: 章节级检查点前缀
	// 拼接规则: "PHASE3_CHAPTER_{N}_CONTENT" / "PHASE3_CHAPTER_{N}_IMAGE_REQS" / "PHASE3_CHAPTER_{N}_IMAGES"
	CheckpointChapterPrefix = "PHASE3_CHAPTER"

	// Phase 3: 合并完成
	CheckpointMerge = "PHASE3_MERGE"
)

// 检查点状态常量
const (
	CheckpointStatusPending = "PENDING"
	CheckpointStatusRunning = "RUNNING"
	CheckpointStatusDone    = "DONE"
	CheckpointStatusFailed  = "FAILED"
)

// ChapterCheckpointKey 生成章节级检查点 Key
// step 可选值: "CONTENT", "IMAGE_REQS", "IMAGES"
func ChapterCheckpointKey(section int, step string) string {
	return fmt.Sprintf("PHASE3_CHAPTER_%d_%s", section, step)
}

// ChapterCheckpointData 章节检查点数据
// 用于序列化/反序列化章节级检查点内容

// ChapterContentCP 章节正文检查点数据
type ChapterContentCP struct {
	Content string `json:"content"`
}

// ChapterImageReqsCP 章节配图需求检查点数据
type ChapterImageReqsCP struct {
	ImageRequirements       []ImageRequirement `json:"imageRequirements"`
	ContentWithPlaceholders string             `json:"contentWithPlaceholders"`
}

// ChapterImagesCP 章节配图结果检查点数据
type ChapterImagesCP struct {
	Images []ImageResult `json:"images"`
}
