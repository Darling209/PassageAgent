package model

import "time"

// MemoryEpisode 情景记忆
// 记录用户在文章生成各阶段的决策和反馈
type MemoryEpisode struct {
	ID           int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	EpisodeID    string    `gorm:"column:episode_id;type:varchar(100);uniqueIndex:uk_episode" json:"episodeId"`
	TaskID       string    `gorm:"column:task_id;type:varchar(64);index" json:"taskId"`
	UserID       int64     `gorm:"column:user_id;index:idx_user_type,priority:1" json:"userId"`
	EpisodeType  string    `gorm:"column:episode_type;type:varchar(32);index:idx_user_type,priority:2" json:"episodeType"`
	Summary      *string   `gorm:"column:summary;type:text" json:"summary"`
	KeyDecisions *string   `gorm:"column:key_decisions;type:json" json:"keyDecisions"`
	UserFeedback *string   `gorm:"column:user_feedback;type:json" json:"userFeedback"`
	Importance   float64   `gorm:"column:importance;default:0.5" json:"importance"`
	AccessCount  int       `gorm:"column:access_count;default:0" json:"accessCount"`
	CreateTime   time.Time `gorm:"column:create_time;autoCreateTime" json:"createTime"`
	UpdateTime   time.Time `gorm:"column:update_time;autoUpdateTime" json:"updateTime"`
	IsDelete     int       `gorm:"column:is_delete;default:0" json:"-"`
}

func (MemoryEpisode) TableName() string {
	return "agent_memory_episode"
}

// MemorySemantic 语义记忆（用户写作画像）
// 存储用户的风格偏好、写作习惯等长期记忆
type MemorySemantic struct {
	ID            int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	ProfileID     string    `gorm:"column:profile_id;type:varchar(64)" json:"profileId"`
	UserID        int64     `gorm:"column:user_id;uniqueIndex:uk_user_key,priority:1" json:"userId"`
	MemoryType    string    `gorm:"column:memory_type;type:varchar(32);uniqueIndex:uk_user_key,priority:2" json:"memoryType"`
	MemoryKey     string    `gorm:"column:memory_key;type:varchar(128);uniqueIndex:uk_user_key,priority:3" json:"memoryKey"`
	MemoryValue   string    `gorm:"column:memory_value;type:text" json:"memoryValue"`
	Confidence    float64   `gorm:"column:confidence;default:0.5" json:"confidence"`
	EvidenceCount int       `gorm:"column:evidence_count;default:1" json:"evidenceCount"`
	CreateTime    time.Time `gorm:"column:create_time;autoCreateTime" json:"createTime"`
	UpdateTime    time.Time `gorm:"column:update_time;autoUpdateTime" json:"updateTime"`
	IsDelete      int       `gorm:"column:is_delete;default:0" json:"-"`
}

func (MemorySemantic) TableName() string {
	return "agent_memory_semantic"
}

// MemoryConversation 对话记忆
// 记录用户与 AI 的对话轮次
type MemoryConversation struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskID     string    `gorm:"column:task_id;type:varchar(64);index:idx_task_turn,priority:1" json:"taskId"`
	UserID     int64     `gorm:"column:user_id;index" json:"userId"`
	TurnIndex  int       `gorm:"column:turn_index" json:"turnIndex"`
	Role       string    `gorm:"column:role;type:varchar(16)" json:"role"`
	Content    string    `gorm:"column:content;type:text" json:"content"`
	CreateTime time.Time `gorm:"column:create_time;autoCreateTime" json:"createTime"`
}

func (MemoryConversation) TableName() string {
	return "agent_memory_conversation"
}

// === 情景记忆类型常量 ===

const (
	EpisodeTypeTitle       = "TITLE_GENERATION"
	EpisodeTypeOutline     = "OUTLINE_GENERATION"
	EpisodeTypeContent     = "CONTENT_GENERATION"
	EpisodeTypeOutlineEdit = "OUTLINE_EDIT"
	EpisodeTypeChapterRegen = "CHAPTER_REGENERATION"
	EpisodeTypeFullRegen    = "FULL_REGENERATION"
)

// === 语义记忆类型常量 ===

const (
	SemanticTypeStyle    = "style"     // 风格偏好
	SemanticTypeStructure = "structure" // 结构偏好
	SemanticTypeTopic    = "topic"      // 话题偏好
)

// === EpisodeArchiveRequest ===

// EpisodeArchiveRequest 情景记忆归档请求
type EpisodeArchiveRequest struct {
	UserID       int64   `json:"userId"`
	TaskID       string  `json:"taskId"`
	EpisodeType  string  `json:"episodeType"`
	Summary      string  `json:"summary"`
	KeyDecisions *string `json:"keyDecisions"` // JSON 数组，记录关键决策点
	UserFeedback *string `json:"userFeedback"` // JSON，记录用户反馈态度
	Importance   float64 `json:"importance"`   // 重要性评分，0 表示使用默认值 0.5
}
