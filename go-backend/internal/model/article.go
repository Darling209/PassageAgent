package model

import (
	"encoding/json"
	"sync"
	"time"
)

// Article 文章实体
type Article struct {
	ID                  int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskID              string     `gorm:"column:taskId;uniqueIndex:uk_taskId" json:"taskId"`
	UserID              int64      `gorm:"column:userId;index:idx_userId" json:"userId"`
	Topic               string     `gorm:"column:topic" json:"topic"`
	UserDescription     *string    `gorm:"column:userDescription;type:text" json:"userDescription"` // 用户补充描述
	MainTitle           *string    `gorm:"column:mainTitle" json:"mainTitle"`
	SubTitle            *string    `gorm:"column:subTitle" json:"subTitle"`
	TitleOptions        *string    `gorm:"column:titleOptions;type:json" json:"titleOptions"` // 标题方案列表（JSON格式）
	Outline             *string    `gorm:"column:outline;type:json" json:"outline"`
	Content             *string    `gorm:"column:content;type:text" json:"content"`
	FullContent         *string    `gorm:"column:fullContent;type:text" json:"fullContent"`
	ChapterContents     *string    `gorm:"column:chapterContents;type:json" json:"chapterContents"`
	Images              *string    `gorm:"column:images;type:json" json:"images"`
	Status              string     `gorm:"column:status;default:PENDING;index:idx_status" json:"status"`
	Phase               string     `gorm:"column:phase;default:PENDING" json:"phase"` // 当前阶段：PENDING/TITLE_GENERATING/TITLE_SELECTING/OUTLINE_GENERATING/OUTLINE_EDITING/CONTENT_GENERATING
	ErrorMessage        *string    `gorm:"column:errorMessage;type:text" json:"errorMessage"`
	Style               string     `gorm:"column:style" json:"style"`                                       // 文章风格：tech/emotional/educational/humorous
	EnabledImageMethods *string    `gorm:"column:enabledImageMethods;type:json" json:"enabledImageMethods"` // 允许的配图方式列表（JSON格式）
	CreateTime          time.Time  `gorm:"column:createTime;autoCreateTime;index:idx_createTime" json:"createTime"`
	CompletedTime       *time.Time `gorm:"column:completedTime" json:"completedTime"`
	GenerationStats     *string    `gorm:"column:generationStats;type:json" json:"generationStats"` // 生成统计（耗时/Token/工具调用）
	UpdateTime          time.Time  `gorm:"column:updateTime;autoUpdateTime" json:"updateTime"`
	IsDelete            int        `gorm:"column:isDelete;default:0" json:"-"`
}

func (Article) TableName() string {
	return "article"
}

// ArticleStatus 文章状态
const (
	StatusPending    = "PENDING"
	StatusProcessing = "PROCESSING"
	StatusCompleted  = "COMPLETED"
	StatusFailed     = "FAILED"
)

// ArticlePhase 文章阶段
const (
	PhasePending           = "PENDING"            // 等待处理
	PhaseTitleGenerating   = "TITLE_GENERATING"   // 生成标题中
	PhaseTitleSelecting    = "TITLE_SELECTING"    // 等待选择标题
	PhaseOutlineGenerating = "OUTLINE_GENERATING" // 生成大纲中
	PhaseOutlineEditing    = "OUTLINE_EDITING"    // 等待编辑大纲
	PhaseContentGenerating = "CONTENT_GENERATING" // 生成正文中
)

// ArticleInfo 文章信息（响应）
type ArticleInfo struct {
	ID                  int64            `json:"id"`
	TaskID              string           `json:"taskId"`
	UserID              int64            `json:"userId"`
	Topic               string           `json:"topic"`
	UserDescription     *string          `json:"userDescription"` // 用户补充描述
	MainTitle           *string          `json:"mainTitle"`
	SubTitle            *string          `json:"subTitle"`
	TitleOptions        []TitleOption    `json:"titleOptions"` // 标题方案列表
	Outline             []OutlineSection `json:"outline"`
	Content             *string          `json:"content"`
	FullContent         *string          `json:"fullContent"`
	ChapterContents     map[int]string   `json:"chapterContents"`
	Images              []ImageResult    `json:"images"`
	Status              string           `json:"status"`
	Phase               string           `json:"phase"` // 当前阶段
	ErrorMessage        *string          `json:"errorMessage"`
	Style               string           `json:"style"`               // 文章风格
	EnabledImageMethods []string         `json:"enabledImageMethods"` // 允许的配图方式列表
	GenerationStats     *GenerationStats `json:"generationStats"`     // 生成统计
	CreateTime          time.Time        `json:"createTime"`
	CompletedTime       *time.Time       `json:"completedTime"`
}

// ToArticleInfo 转换为文章信息
func (a *Article) ToArticleInfo() *ArticleInfo {
	if a == nil {
		return nil
	}

	info := &ArticleInfo{
		ID:              a.ID,
		TaskID:          a.TaskID,
		UserID:          a.UserID,
		Topic:           a.Topic,
		UserDescription: a.UserDescription,
		MainTitle:       a.MainTitle,
		SubTitle:        a.SubTitle,
		Content:         a.Content,
		FullContent:     a.FullContent,
		Status:          a.Status,
		Phase:           a.Phase,
		ErrorMessage:    a.ErrorMessage,
		Style:           a.Style,
		CreateTime:      a.CreateTime,
		CompletedTime:   a.CompletedTime,
	}

	// 解析 JSON 字段
	if a.TitleOptions != nil {
		parseJSON(*a.TitleOptions, &info.TitleOptions)
	}
	if a.Outline != nil {
		parseJSON(*a.Outline, &info.Outline)
	}
	if a.Images != nil {
		parseJSON(*a.Images, &info.Images)
	}
	if a.EnabledImageMethods != nil && *a.EnabledImageMethods != "" {
		parseJSON(*a.EnabledImageMethods, &info.EnabledImageMethods)
	}
	if a.GenerationStats != nil && *a.GenerationStats != "" {
		var stats GenerationStats
		parseJSON(*a.GenerationStats, &stats)
		if stats.DurationMs > 0 || stats.TotalTokens > 0 {
			info.GenerationStats = &stats
		}
	}
	if a.ChapterContents != nil {
		var cc map[int]string
		if err := json.Unmarshal([]byte(*a.ChapterContents), &cc); err == nil {
			info.ChapterContents = cc
		}
	}

	return info
}

// ArticleState 文章生成状态（智能体间共享）
type ArticleState struct {
	TaskID                  string             `json:"taskId"`
	UserID                  int64              `json:"userId"`              // [NEW] 用户 ID（记忆模块需要）
	Topic                   string             `json:"topic"`
	UserDescription         string             `json:"userDescription"`     // 用户补充描述
	Style                   string             `json:"style"`               // 文章风格
	Phase                   string             `json:"phase"`               // 当前阶段
	EnabledImageMethods     []string           `json:"enabledImageMethods"` // 允许的配图方式列表
	TitleOptions            []TitleOption      `json:"titleOptions"`        // 标题方案列表
	Title                   *TitleResult       `json:"title"`
	Outline                 *OutlineResult     `json:"outline"`
	SearchResults           []SearchResult     `json:"searchResults"`           // 联网搜索结果
	Content                 string             `json:"content"`
	ContentWithPlaceholders string             `json:"contentWithPlaceholders"` // 包含占位符的正文
	FullContent             string             `json:"fullContent"`
	ImageRequirements       []ImageRequirement `json:"imageRequirements"`
	Images                  []ImageResult      `json:"images"`

	// === 章节级并行状态 ===
	// ChapterResults 各章节生成结果（按 section 序号索引）
	ChapterResults  map[int]*ChapterResult `json:"chapterResults,omitempty"`
	// ChapterContexts 各章节的上下文信息（用于连贯性注入），key = section序号
	ChapterContexts map[int]string `json:"chapterContexts,omitempty"`

	// === 参考文件相关 [NEW] ===
	ReferenceMaterials []ReferenceMaterial `json:"referenceMaterials,omitempty"` // 解析后的参考素材
	HasImageReferences bool                `json:"hasImageReferences"`           // 是否包含图片参考

	// === 记忆模块 [NEW] ===
	MemoryInjection string `json:"-"` // Prompt 级记忆注入文本（简单 Agent 使用）

	// === 运行时统计采集 ===
	StartTime             int64           `json:"-"` // 文章生成开始时间（UnixMillis）
	TotalPromptTokens     int             `json:"-"` // 提示词 Token 累计
	TotalCompletionTokens int             `json:"-"` // 补全 Token 累计
	TotalTokens           int             `json:"-"` // 总 Token 累计
	ToolCalls             []AgentToolCall `json:"-"` // 工具调用记录列表
	muStats               sync.Mutex      `json:"-"` // 保护并发写入
}

// AddTokenUsage 并发安全地累加 Token 用量
func (s *ArticleState) AddTokenUsage(promptTokens, completionTokens, totalTokens int) {
	s.muStats.Lock()
	defer s.muStats.Unlock()
	s.TotalPromptTokens += promptTokens
	s.TotalCompletionTokens += completionTokens
	s.TotalTokens += totalTokens
}

// AddToolCall 并发安全地追加工具调用记录
func (s *ArticleState) AddToolCall(agentName, toolName string) {
	s.muStats.Lock()
	defer s.muStats.Unlock()
	s.ToolCalls = append(s.ToolCalls, AgentToolCall{
		AgentName: agentName,
		ToolName:  toolName,
		Timestamp: time.Now().UnixMilli(),
	})
}

// ChapterResult 单个章节的生成结果
type ChapterResult struct {
	Section                  int                `json:"section"`
	Title                    string             `json:"title"`
	Content                  string             `json:"content"`                  // 该章节正文
	ContentWithPlaceholders  string             `json:"contentWithPlaceholders"`  // 含占位符的版本
	ImageRequirements        []ImageRequirement `json:"imageRequirements"`
	Images                   []ImageResult      `json:"images"`
	Status                   string             `json:"status"` // PENDING / GENERATING / CONTENT_DONE / IMAGES_DONE / FAILED
}

// ChapterStatus 章节状态常量
const (
	ChapterStatusPending    = "PENDING"
	ChapterStatusGenerating = "GENERATING"
	ChapterStatusContentDone = "CONTENT_DONE"
	ChapterStatusImagesDone  = "IMAGES_DONE"
	ChapterStatusFailed      = "FAILED"
)

// TitleOption 标题方案
type TitleOption struct {
	MainTitle string `json:"mainTitle"`
	SubTitle  string `json:"subTitle"`
}

// TitleResult 标题结果
type TitleResult struct {
	MainTitle string `json:"mainTitle"`
	SubTitle  string `json:"subTitle"`
}

// OutlineResult 大纲结果
type OutlineResult struct {
	Sections []OutlineSection `json:"sections"`
}

// OutlineSection 大纲章节
type OutlineSection struct {
	Section int      `json:"section"`
	Title   string   `json:"title"`
	Points  []string `json:"points"`
}

// ImageRequirement 配图需求
type ImageRequirement struct {
	Position      int    `json:"position"`
	Type          string `json:"type"`
	SectionTitle  string `json:"sectionTitle"`
	SectionIndex  int    `json:"sectionIndex"`  // 所属章节序号（升级：支持章节级配图）
	ImageSource   string `json:"imageSource"`   // PEXELS/NANO_BANANA/MERMAID/ICONIFY/EMOJI_PACK/SVG_DIAGRAM
	Keywords      string `json:"keywords"`
	Prompt        string `json:"prompt"`
	PlaceholderID string `json:"placeholderId"` // {{IMAGE_PLACEHOLDER_N}}
}

// ImageResult 配图结果
type ImageResult struct {
	Position      int    `json:"position"`
	URL           string `json:"url"`
	Method        string `json:"method"`
	Keywords      string `json:"keywords"`
	SectionTitle  string `json:"sectionTitle"`
	Description   string `json:"description"`
	PlaceholderID string `json:"placeholderId"` // {{IMAGE_PLACEHOLDER_N}}
}

// AgentToolCall 工具调用记录
type AgentToolCall struct {
	AgentName string `json:"agentName"` // agent3_generate_content / chapter_writer_2
	ToolName  string `json:"toolName"`  // web_search / fact_check / seo_optimize
	Timestamp int64  `json:"timestamp"` // UnixMillis
}

// GenerationStats 文章生成统计
type GenerationStats struct {
	DurationMs            int             `json:"durationMs"`
	TotalPromptTokens     int             `json:"totalPromptTokens"`
	TotalCompletionTokens int             `json:"totalCompletionTokens"`
	TotalTokens           int             `json:"totalTokens"`
	ToolCalls             []AgentToolCall `json:"toolCalls"`
}

// SearchResult 联网搜索结果
type SearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"` // 摘要/内容片段
}
