package config

import (
	"fmt"
	"os"

	"github.com/spf13/viper"
)

// Config 应用配置
type Config struct {
	Server     ServerConfig     `mapstructure:"server"`
	Database   DatabaseConfig   `mapstructure:"database"`
	Redis      RedisConfig      `mapstructure:"redis"`
	Session    SessionConfig    `mapstructure:"session"`
	AI         AIConfig         `mapstructure:"ai"`
	Agent      AgentConfig      `mapstructure:"agent"`
	Generation GenerationConfig `mapstructure:"generation"`
	Memory     MemoryConfig     `mapstructure:"memory"`
	Pexels     PexelsConfig     `mapstructure:"pexels"`
	Iconify    IconifyConfig    `mapstructure:"iconify"`
	Mermaid    MermaidConfig    `mapstructure:"mermaid"`
	DashScopeImage DashScopeImageConfig `mapstructure:"dashscope_image"`
	SVGDiagram SVGDiagramConfig `mapstructure:"svg_diagram"`
	EmojiPack  EmojiPackConfig  `mapstructure:"emoji_pack"`
	COS        COSConfig        `mapstructure:"cos"`
	Stripe     StripeConfig     `mapstructure:"stripe"`
	WebSearch  WebSearchConfig  `mapstructure:"web_search"`
	FileUpload FileUploadConfig `mapstructure:"file_upload"`
	RabbitMQ   RabbitMQConfig   `mapstructure:"rabbitmq"`
	Log        LogConfig        `mapstructure:"log"`
}

// ServerConfig 服务器配置
type ServerConfig struct {
	Port        int    `mapstructure:"port"`
	ContextPath string `mapstructure:"context_path"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	Host         string `mapstructure:"host"`
	Port         int    `mapstructure:"port"`
	Name         string `mapstructure:"name"`
	User         string `mapstructure:"user"`
	Password     string `mapstructure:"password"`
	MaxIdleConns int    `mapstructure:"max_idle_conns"`
	MaxOpenConns int    `mapstructure:"max_open_conns"`
}

// RedisConfig Redis配置
type RedisConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	DB       int    `mapstructure:"db"`
	Password string `mapstructure:"password"`
}

// SessionConfig Session配置
type SessionConfig struct {
	Secret string `mapstructure:"secret"`
	MaxAge int    `mapstructure:"max_age"`
}

// AIConfig AI 配置
type AIConfig struct {
	DashScope DashScopeConfig `mapstructure:"dashscope"`
}

// DashScopeConfig 阿里云 DashScope 配置
type DashScopeConfig struct {
	APIKey          string `mapstructure:"api_key"`
	Model           string `mapstructure:"model"`
	MultimodalModel string `mapstructure:"multimodal_model"` // 多模态模型（qwen3-vl-plus）
}

// AgentConfig 智能体配置
type AgentConfig struct {
	Orchestrator  OrchestratorConfig `mapstructure:"orchestrator"`
	MaxIterations int                `mapstructure:"max_iterations"`
}

// OrchestratorConfig 智能体编排器配置
type OrchestratorConfig struct {
	Enabled bool `mapstructure:"enabled"` // 是否启用多智能体编排模式
}

// PexelsConfig Pexels 配置
type PexelsConfig struct {
	APIKey string `mapstructure:"api_key"`
}

// IconifyConfig Iconify 配置
type IconifyConfig struct {
	BaseURL string `mapstructure:"base_url"`
	Timeout int    `mapstructure:"timeout"` // 毫秒
}

// MermaidConfig Mermaid 配置
type MermaidConfig struct {
	CLI          string `mapstructure:"cli"`           // mmdc 命令路径
	OutputFormat string `mapstructure:"output_format"` // png/svg/pdf
	Theme        string `mapstructure:"theme"`         // default/dark/forest
	Width        int    `mapstructure:"width"`
	Height       int    `mapstructure:"height"`
	Timeout      int    `mapstructure:"timeout"` // 毫秒
}

// DashScopeImageConfig 阿里云 DashScope AI 生图配置
// 支持的模型: wanx-v1, wan2.2-t2i-flash, wan2.2-t2i-plus, wan2.7-image-pro
type DashScopeImageConfig struct {
	APIKey string `mapstructure:"api_key"` // 可选，留空则使用 AI 配置中的 DashScope API Key
	Model  string `mapstructure:"model"`   // wanx-v1（通义万相）
	Size   string `mapstructure:"size"`    // 1024*1024
}

// SVGDiagramConfig SVG 示意图配置
type SVGDiagramConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// EmojiPackConfig 表情包配置
type EmojiPackConfig struct {
	Suffix  string `mapstructure:"suffix"`  // "表情包"
	Timeout int    `mapstructure:"timeout"` // 毫秒
}

// COSConfig 腾讯云 COS 配置
type COSConfig struct {
	SecretID  string `mapstructure:"secret_id"`
	SecretKey string `mapstructure:"secret_key"`
	Region    string `mapstructure:"region"`
	Bucket    string `mapstructure:"bucket"`
	Domain    string `mapstructure:"domain"` // CDN 域名（可选）
}

// StripeConfig Stripe 支付配置
type StripeConfig struct {
	APIKey        string `mapstructure:"api_key"`
	WebhookSecret string `mapstructure:"webhook_secret"`
	SuccessURL    string `mapstructure:"success_url"`
	CancelURL     string `mapstructure:"cancel_url"`
}

// WebSearchConfig 联网搜索配置（Tavily）
type WebSearchConfig struct {
	Enabled    bool   `mapstructure:"enabled"`
	APIKey     string `mapstructure:"api_key"`
	MaxResults int    `mapstructure:"max_results"` // 每次搜索最大结果数，默认 5
}

// FileUploadConfig 文件上传配置
type FileUploadConfig struct {
	MaxFileSize         int64    `mapstructure:"max_file_size"`          // 单文件最大大小 (bytes)，默认 10MB
	MaxTotalSize        int64    `mapstructure:"max_total_size"`         // 单次请求总计最大大小 (bytes)，默认 50MB
	MaxFiles            int      `mapstructure:"max_files"`              // 单任务关联文件数上限，默认 10
	AllowedImageTypes   []string `mapstructure:"allowed_image_types"`    // 允许的图片 MIME 类型
	AllowedDocumentExts []string `mapstructure:"allowed_document_exts"`  // 允许的文档扩展名
	AllowedTableExts    []string `mapstructure:"allowed_table_exts"`     // 允许的表格扩展名
	TempDir             string   `mapstructure:"temp_dir"`               // 临时文件目录（COS降级时使用）
	ExpireAfterComplete int      `mapstructure:"expire_after_complete"`  // 任务完成后过期小时数，默认 1
	ExpireAfterFailed   int      `mapstructure:"expire_after_failed"`    // 任务失败后过期小时数，默认 24
	ExpireAfterPending  int      `mapstructure:"expire_after_pending"`   // PENDING超时分钟数，默认 30
	ExpiredDBRetainDays int      `mapstructure:"expired_db_retain_days"` // EXPIRED 状态 DB 记录保留天数，默认 7
	CleanupIntervalMin  int      `mapstructure:"cleanup_interval_min"`   // 清理任务间隔分钟数，默认 10
}

// GenerationConfig 生成配置（章节并行 + 配图控制）
type GenerationConfig struct {
	// 章节并行配置
	ChapterParallelEnabled bool `mapstructure:"chapter_parallel_enabled"` // 是否启用章节并行，默认 false
	MaxChapterConcurrency  int  `mapstructure:"max_chapter_concurrency"`  // 最大并发章节数，默认 2
	// 配图配置
	ImagePerChapterEnabled bool `mapstructure:"image_per_chapter_enabled"` // 边写边配图开关，默认 true
	// 审核配置
	CoherenceCheckEnabled bool `mapstructure:"coherence_check_enabled"` // 全文连贯性审核，默认 false
}

// MemoryConfig 记忆模块配置
type MemoryConfig struct {
	Enabled       bool              `mapstructure:"enabled"`
	Semantic      SemanticConfig    `mapstructure:"semantic"`
	Episodic      EpisodicConfig    `mapstructure:"episodic"`
	Injection     InjectionConfig   `mapstructure:"injection"`
	Summarization SummarizationConfig `mapstructure:"summarization"`
	Cleanup       CleanupConfig     `mapstructure:"cleanup"`
}

// SemanticConfig 语义记忆配置
type SemanticConfig struct {
	MinConfidence float64 `mapstructure:"min_confidence"` // 注入 Prompt 的最低置信度，默认 0.5
	MaxEntries    int     `mapstructure:"max_entries"`    // 每次注入最多条数，默认 10
}

// EpisodicConfig 情景记忆配置
type EpisodicConfig struct {
	MaxPerUser    int `mapstructure:"max_per_user"`    // 每用户最大情景记忆数，默认 100
	RetentionDays int `mapstructure:"retention_days"`  // 低重要性情景保留天数，默认 90
}

// InjectionConfig 记忆注入配置
type InjectionConfig struct {
	MaxEpisodic     int `mapstructure:"max_episodic"`     // Prompt 中最多注入几条情景记忆，默认 3
	MaxConversation int `mapstructure:"max_conversation"` // Prompt 中最多注入几轮对话，默认 10
}

// SummarizationConfig 框架原生摘要中间件配置
type SummarizationConfig struct {
	Enabled       bool `mapstructure:"enabled"`
	TriggerTokens int  `mapstructure:"trigger_tokens"` // 超过此 token 数触发摘要，默认 4000
}

// CleanupConfig 清理配置
type CleanupConfig struct {
	IntervalHours int `mapstructure:"interval_hours"` // 清理间隔（小时），默认 6
}

// RabbitMQConfig RabbitMQ 配置（WSL Ubuntu 安装，Windows 经 localhost 访问；Docker 环境通过环境变量覆盖）
type RabbitMQConfig struct {
	Enabled              bool   `mapstructure:"enabled"`                // false 或连接失败时：任务队列降级为裸 goroutine，事件直接处理
	Host                 string `mapstructure:"host"`
	Port                 int    `mapstructure:"port"`
	User                 string `mapstructure:"user"`
	Password             string `mapstructure:"password"`
	Vhost                string `mapstructure:"vhost"`
	TaskExchange         string `mapstructure:"task_exchange"`
	EventExchange        string `mapstructure:"event_exchange"`
	TaskQueue            string `mapstructure:"task_queue"`
	NotificationQueue    string `mapstructure:"notification_queue"`
	DeadExchange         string `mapstructure:"dead_exchange"`
	DeadQueue            string `mapstructure:"dead_queue"`
	TaskWorkers          int    `mapstructure:"task_workers"`           // 并发任务数（背压点），默认 4
	ReconnectIntervalSec int    `mapstructure:"reconnect_interval_sec"` // 断线重连间隔秒数，默认 3
}

// LogConfig 日志配置
type LogConfig struct {
	Level    string `mapstructure:"level"`
	FilePath string `mapstructure:"file_path"`
}

// LoadConfig 加载配置文件
// 支持通过环境变量覆盖配置（Docker 部署时使用）
func LoadConfig(configPath string) (*Config, error) {
	v := viper.New()
	v.SetConfigFile(configPath)
	v.SetConfigType("yaml")

	// 读取配置文件
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	var config Config
	if err := v.Unmarshal(&config); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %w", err)
	}

	// 环境变量覆盖配置（Docker 部署时使用）
	applyEnvOverrides(&config)

	return &config, nil
}

// applyEnvOverrides 使用环境变量覆盖配置
// 参考 Spring Boot 的 ${VAR:default} 机制
func applyEnvOverrides(cfg *Config) {
	// 数据库配置
	if val := getEnv("DB_HOST", ""); val != "" {
		cfg.Database.Host = val
	}
	if val := getEnv("DB_PORT", ""); val != "" {
		fmt.Sscanf(val, "%d", &cfg.Database.Port)
	}
	if val := getEnv("DB_NAME", ""); val != "" {
		cfg.Database.Name = val
	}
	if val := getEnv("DB_USER", ""); val != "" {
		cfg.Database.User = val
	}
	if val := getEnv("DB_PASSWORD", ""); val != "" {
		cfg.Database.Password = val
	}

	// Redis 配置
	if val := getEnv("REDIS_HOST", ""); val != "" {
		cfg.Redis.Host = val
	}
	if val := getEnv("REDIS_PORT", ""); val != "" {
		fmt.Sscanf(val, "%d", &cfg.Redis.Port)
	}
	if val := getEnv("REDIS_PASSWORD", ""); val != "" {
		cfg.Redis.Password = val
	}

	// AI 配置
	if val := getEnv("DASHSCOPE_API_KEY", ""); val != "" {
		cfg.AI.DashScope.APIKey = val
	}

	// Pexels 配置
	if val := getEnv("PEXELS_API_KEY", ""); val != "" {
		cfg.Pexels.APIKey = val
	}

	// DashScope 生图配置
	if val := getEnv("DASHSCOPE_IMAGE_API_KEY", ""); val != "" {
		cfg.DashScopeImage.APIKey = val
	}
	// 如果生图 API Key 未单独配置，复用 AI 配置中的 DashScope API Key
	if cfg.DashScopeImage.APIKey == "" {
		cfg.DashScopeImage.APIKey = cfg.AI.DashScope.APIKey
	}

	// 多模态模型默认值
	if cfg.AI.DashScope.MultimodalModel == "" {
		cfg.AI.DashScope.MultimodalModel = "qwen3-vl-plus"
	}
	// 文件上传配置默认值
	if cfg.FileUpload.MaxFileSize == 0 {
		cfg.FileUpload.MaxFileSize = 10 * 1024 * 1024 // 10MB
	}
	if cfg.FileUpload.MaxTotalSize == 0 {
		cfg.FileUpload.MaxTotalSize = 50 * 1024 * 1024 // 50MB
	}
	if cfg.FileUpload.MaxFiles == 0 {
		cfg.FileUpload.MaxFiles = 10
	}
	if len(cfg.FileUpload.AllowedImageTypes) == 0 {
		cfg.FileUpload.AllowedImageTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}
	}
	if len(cfg.FileUpload.AllowedDocumentExts) == 0 {
		cfg.FileUpload.AllowedDocumentExts = []string{".docx", ".md", ".txt"}
	}
	if len(cfg.FileUpload.AllowedTableExts) == 0 {
		cfg.FileUpload.AllowedTableExts = []string{".csv", ".xlsx"}
	}
	if cfg.FileUpload.TempDir == "" {
		cfg.FileUpload.TempDir = "./uploads/ref"
	}
	if cfg.FileUpload.ExpireAfterComplete == 0 {
		cfg.FileUpload.ExpireAfterComplete = 1
	}
	if cfg.FileUpload.ExpireAfterFailed == 0 {
		cfg.FileUpload.ExpireAfterFailed = 24
	}
	if cfg.FileUpload.ExpireAfterPending == 0 {
		cfg.FileUpload.ExpireAfterPending = 30
	}
	if cfg.FileUpload.ExpiredDBRetainDays == 0 {
		cfg.FileUpload.ExpiredDBRetainDays = 7
	}
	if cfg.FileUpload.CleanupIntervalMin == 0 {
		cfg.FileUpload.CleanupIntervalMin = 10
	}

	// 记忆模块默认值
	if cfg.Memory.Semantic.MinConfidence == 0 {
		cfg.Memory.Semantic.MinConfidence = 0.5
	}
	if cfg.Memory.Semantic.MaxEntries == 0 {
		cfg.Memory.Semantic.MaxEntries = 10
	}
	if cfg.Memory.Episodic.MaxPerUser == 0 {
		cfg.Memory.Episodic.MaxPerUser = 100
	}
	if cfg.Memory.Episodic.RetentionDays == 0 {
		cfg.Memory.Episodic.RetentionDays = 90
	}
	if cfg.Memory.Injection.MaxEpisodic == 0 {
		cfg.Memory.Injection.MaxEpisodic = 3
	}
	if cfg.Memory.Injection.MaxConversation == 0 {
		cfg.Memory.Injection.MaxConversation = 10
	}
	if cfg.Memory.Summarization.TriggerTokens == 0 {
		cfg.Memory.Summarization.TriggerTokens = 4000
	}
	if cfg.Memory.Cleanup.IntervalHours == 0 {
		cfg.Memory.Cleanup.IntervalHours = 6
	}

	// Stripe 配置
	if val := getEnv("STRIPE_API_KEY", ""); val != "" {
		cfg.Stripe.APIKey = val
	}
	if val := getEnv("STRIPE_WEBHOOK_SECRET", ""); val != "" {
		cfg.Stripe.WebhookSecret = val
	}

	// 联网搜索配置
	if val := getEnv("WEB_SEARCH_API_KEY", ""); val != "" {
		cfg.WebSearch.APIKey = val
	}
	if val := getEnv("WEB_SEARCH_ENABLED", ""); val != "" {
		cfg.WebSearch.Enabled = val == "true" || val == "1"
	}

	// 腾讯云 COS 配置
	if val := getEnv("TENCENT_COS_SECRET_ID", ""); val != "" {
		cfg.COS.SecretID = val
	}
	if val := getEnv("TENCENT_COS_SECRET_KEY", ""); val != "" {
		cfg.COS.SecretKey = val
	}
	if val := getEnv("TENCENT_COS_REGION", ""); val != "" {
		cfg.COS.Region = val
	}
	if val := getEnv("TENCENT_COS_BUCKET", ""); val != "" {
		cfg.COS.Bucket = val
	}

	// RabbitMQ 配置
	if val := getEnv("RABBITMQ_ENABLED", ""); val != "" {
		cfg.RabbitMQ.Enabled = val == "true" || val == "1"
	}
	if val := getEnv("RABBITMQ_HOST", ""); val != "" {
		cfg.RabbitMQ.Host = val
	}
	if val := getEnv("RABBITMQ_PORT", ""); val != "" {
		fmt.Sscanf(val, "%d", &cfg.RabbitMQ.Port)
	}
	if val := getEnv("RABBITMQ_USER", ""); val != "" {
		cfg.RabbitMQ.User = val
	}
	if val := getEnv("RABBITMQ_PASSWORD", ""); val != "" {
		cfg.RabbitMQ.Password = val
	}
	if cfg.RabbitMQ.Vhost == "" {
		cfg.RabbitMQ.Vhost = "/"
	}
	if cfg.RabbitMQ.TaskWorkers == 0 {
		cfg.RabbitMQ.TaskWorkers = 4
	}
	if cfg.RabbitMQ.ReconnectIntervalSec == 0 {
		cfg.RabbitMQ.ReconnectIntervalSec = 3
	}
}

// getEnv 获取环境变量，如果不存在则返回默认值
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// GetDSN 获取数据库连接字符串
func (c *DatabaseConfig) GetDSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		c.User,
		c.Password,
		c.Host,
		c.Port,
		c.Name,
	)
}

// GetRedisAddr 获取 Redis 地址
func (c *RedisConfig) GetRedisAddr() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

// GetAMQPURL 获取 RabbitMQ 连接串
func (c *RabbitMQConfig) GetAMQPURL() string {
	return fmt.Sprintf("amqp://%s:%s@%s:%d%s",
		c.User, c.Password, c.Host, c.Port, c.Vhost)
}
