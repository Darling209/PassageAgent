package model

import "time"

// ReferenceFile 参考文件实体
type ReferenceFile struct {
	ID         int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	FileID     string     `gorm:"column:fileId;uniqueIndex:uk_fileId" json:"fileId"`
	TaskID     string     `gorm:"column:taskId;index:idx_taskId" json:"taskId"`
	UserID     int64      `gorm:"column:userId;index:idx_userId" json:"userId"`
	FileName   string     `gorm:"column:fileName" json:"fileName"`
	FileType   string     `gorm:"column:fileType" json:"fileType"`
	MimeType   string     `gorm:"column:mimeType" json:"mimeType"`
	FileSize   int64      `gorm:"column:fileSize" json:"fileSize"`
	CosURL     string     `gorm:"column:cosUrl" json:"cosUrl"`
	ParsedText *string    `gorm:"column:parsedText;type:longtext" json:"parsedText"`
	Status     string     `gorm:"column:status;index:idx_status" json:"status"`
	ExpireTime *time.Time `gorm:"column:expireTime" json:"expireTime"`
	CreateTime time.Time  `gorm:"column:createTime;autoCreateTime" json:"createTime"`
	UpdateTime time.Time  `gorm:"column:updateTime;autoUpdateTime" json:"updateTime"`
}

func (ReferenceFile) TableName() string { return "reference_file" }

// 文件类型常量
const (
	FileTypeImage    = "IMAGE"
	FileTypeDocument = "DOCUMENT"
	FileTypeTable    = "TABLE"
)

// 文件状态常量
const (
	FileStatusInUse     = "IN_USE"
	FileStatusProcessed = "PROCESSED"
	FileStatusExpired   = "EXPIRED"
)

// ReferenceMaterial 解析后的参考素材（注入 ArticleState）
type ReferenceMaterial struct {
	FileID     string `json:"fileId"`
	FileName   string `json:"fileName"`
	FileType   string `json:"fileType"`
	ImageURL   string `json:"imageUrl,omitempty"`
	ParsedText string `json:"parsedText,omitempty"`
}
