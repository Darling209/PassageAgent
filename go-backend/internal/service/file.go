package service

import (
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/h2non/filetype"
	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/store"
)

// FileService 文件管理服务
type FileService struct {
	cosService *CosService
	parser     *FileParserService
	store      *store.ReferenceFileStore
	cfg        *config.FileUploadConfig
	localMode  bool // COS 不可用时降级到本地存储
}

// NewFileService 创建文件管理服务
func NewFileService(
	cosService *CosService,
	store *store.ReferenceFileStore,
	cfg *config.FileUploadConfig,
) *FileService {
	return &FileService{
		cosService: cosService,
		parser:     NewFileParserService(),
		store:      store,
		cfg:        cfg,
		localMode:  cosService == nil,
	}
}

// ProcessUploadedFiles 处理上传的文件：校验→上传→解析→入库→构建 ReferenceMaterial
func (s *FileService) ProcessUploadedFiles(
	taskID string,
	userID int64,
	fileHeaders []*multipart.FileHeader,
) ([]model.ReferenceMaterial, error) {
	if len(fileHeaders) == 0 {
		return nil, nil
	}

	// 文件数量校验
	if len(fileHeaders) > s.cfg.MaxFiles {
		return nil, fmt.Errorf("单任务最多关联 %d 个文件，当前 %d 个", s.cfg.MaxFiles, len(fileHeaders))
	}

	var totalSize int64
	for _, fh := range fileHeaders {
		totalSize += fh.Size
	}
	if totalSize > s.cfg.MaxTotalSize {
		return nil, fmt.Errorf("文件总大小超过限制 %d MB", s.cfg.MaxTotalSize/(1024*1024))
	}

	var materials []model.ReferenceMaterial

	for _, fh := range fileHeaders {
		material, err := s.processSingleFile(taskID, userID, fh)
		if err != nil {
			log.Printf("处理文件失败 [%s]: %v（跳过该文件继续）", fh.Filename, err)
			continue
		}
		materials = append(materials, *material)
	}

	return materials, nil
}

// processSingleFile 处理单个文件
func (s *FileService) processSingleFile(
	taskID string,
	userID int64,
	fh *multipart.FileHeader,
) (*model.ReferenceMaterial, error) {
	// 1. 打开文件读取内容
	file, err := fh.Open()
	if err != nil {
		return nil, fmt.Errorf("打开文件失败: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("读取文件失败: %w", err)
	}

	// 2. 校验文件大小
	if int64(len(data)) > s.cfg.MaxFileSize {
		return nil, fmt.Errorf("文件 %s 大小 %d 超过限制 %d MB",
			fh.Filename, len(data), s.cfg.MaxFileSize/(1024*1024))
	}

	// 3. MIME 类型检测（魔数 + Content-Type 双重校验）
	mimeType, err := s.detectMimeType(data, fh)
	if err != nil {
		return nil, err
	}

	// 4. 校验是否为允许的类型
	fileType, err := s.validateMimeType(mimeType, fh.Filename)
	if err != nil {
		return nil, err
	}

	// 5. 生成 fileId 和 COS 路径
	fileID := uuid.NewString()
	ext := s.getExtension(mimeType, fh.Filename)
	cosPath := fmt.Sprintf("uploads/ref/%s/%s%s", taskID, fileID, ext)

	// 6. 上传文件到 COS（或本地）
	var cosURL string
	if s.localMode {
		cosURL = cosPath // 降级到本地路径
		// TODO: 保存到本地文件
	} else {
		cosURL, err = s.cosService.UploadBytes(data, mimeType, fileID+ext, fmt.Sprintf("uploads/ref/%s", taskID))
		if err != nil {
			return nil, fmt.Errorf("上传到 COS 失败: %w", err)
		}
	}

	// 7. 解析文档/表格内容
	var parsedText *string
	if fileType != model.FileTypeImage {
		text, parseErr := s.parser.Parse(fileType, mimeType, data)
		if parseErr != nil {
			log.Printf("解析文件失败 [%s]: %v（继续处理）", fh.Filename, parseErr)
		} else if text != "" {
			parsedText = &text
		}
	}

	// 8. 创建数据库记录
	now := time.Now()
	dbFile := &model.ReferenceFile{
		FileID:     fileID,
		TaskID:     taskID,
		UserID:     userID,
		FileName:   fh.Filename,
		FileType:   fileType,
		MimeType:   mimeType,
		FileSize:   int64(len(data)),
		CosURL:     cosURL,
		ParsedText: parsedText,
		Status:     model.FileStatusInUse,
		CreateTime: now,
	}

	if parsedText != nil {
		dbFile.Status = model.FileStatusProcessed
	}

	if err := s.store.Create(dbFile); err != nil {
		return nil, fmt.Errorf("创建文件记录失败: %w", err)
	}

	// 9. 构建 ReferenceMaterial
	material := &model.ReferenceMaterial{
		FileID:   fileID,
		FileName: fh.Filename,
		FileType: fileType,
	}
	if fileType == model.FileTypeImage {
		material.ImageURL = cosURL
	}
	if parsedText != nil {
		material.ParsedText = *parsedText
	}

	return material, nil
}

// detectMimeType 使用魔数检测 + Content-Type 双重校验
func (s *FileService) detectMimeType(data []byte, fh *multipart.FileHeader) (string, error) {
	// 优先使用魔数检测
	kind, err := filetype.Match(data)
	if err == nil && kind != filetype.Unknown {
		return kind.MIME.Value, nil
	}

	// 降级：使用 Content-Type
	if fh.Header.Get("Content-Type") != "" {
		return fh.Header.Get("Content-Type"), nil
	}

	// 再次降级：根据扩展名推断
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	switch ext {
	case ".png":
		return "image/png", nil
	case ".jpg", ".jpeg":
		return "image/jpeg", nil
	case ".webp":
		return "image/webp", nil
	case ".gif":
		return "image/gif", nil
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document", nil
	case ".md":
		return "text/markdown", nil
	case ".txt":
		return "text/plain", nil
	case ".csv":
		return "text/csv", nil
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
	default:
		return "", fmt.Errorf("无法识别文件类型: %s", fh.Filename)
	}
}

// validateMimeType 校验 MIME 类型是否在允许列表中
func (s *FileService) validateMimeType(mimeType, fileName string) (string, error) {
	mimeType = strings.ToLower(mimeType)

	// 检查图片
	for _, allowed := range s.cfg.AllowedImageTypes {
		if mimeType == allowed {
			return model.FileTypeImage, nil
		}
	}

	// 检查文档
	ext := strings.ToLower(filepath.Ext(fileName))
	for _, allowed := range s.cfg.AllowedDocumentExts {
		if ext == allowed {
			return model.FileTypeDocument, nil
		}
	}

	// 检查表格
	for _, allowed := range s.cfg.AllowedTableExts {
		if ext == allowed {
			return model.FileTypeTable, nil
		}
	}

	return "", fmt.Errorf("文件类型不支持: %s (%s)", fileName, mimeType)
}

// getExtension 获取文件扩展名
func (s *FileService) getExtension(mimeType, fileName string) string {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext != "" {
		return ext
	}
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return ".docx"
	case "text/markdown", "text/x-markdown":
		return ".md"
	case "text/plain":
		return ".txt"
	case "text/csv":
		return ".csv"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return ".xlsx"
	default:
		return ".bin"
	}
}

// GetFileInfo 获取文件信息
func (s *FileService) GetFileInfo(fileID string, userID int64, isAdmin bool) (*model.ReferenceFile, error) {
	file, err := s.store.GetByFileID(fileID)
	if err != nil {
		return nil, err
	}
	if !isAdmin && file.UserID != userID {
		return nil, fmt.Errorf("无权访问该文件")
	}
	return file, nil
}

// DeleteFile 删除单个文件
func (s *FileService) DeleteFile(fileID string, userID int64, isAdmin bool) error {
	file, err := s.store.GetByFileID(fileID)
	if err != nil {
		return err
	}
	if !isAdmin && file.UserID != userID {
		return fmt.Errorf("无权删除该文件")
	}

	// 删除 COS 文件
	if !s.localMode && s.cosService != nil {
		cosPath := strings.TrimPrefix(file.CosURL, fmt.Sprintf("https://%s.cos.%s.myqcloud.com/",
			s.cosService.config.Bucket, s.cosService.config.Region))
		if err := s.cosService.DeleteObject(cosPath); err != nil {
			log.Printf("删除 COS 文件失败: %v", err)
		}
	}

	// 标记为 EXPIRED
	return s.store.UpdateStatus(fileID, model.FileStatusExpired)
}

// DeleteTaskFiles 删除任务的所有参考文件
func (s *FileService) DeleteTaskFiles(taskID string) error {
	files, err := s.store.ListByTaskID(taskID)
	if err != nil {
		return err
	}

	for _, file := range files {
		// 删除 COS 文件
		if !s.localMode && s.cosService != nil {
			cosPath := strings.TrimPrefix(file.CosURL, fmt.Sprintf("https://%s.cos.%s.myqcloud.com/",
				s.cosService.config.Bucket, s.cosService.config.Region))
			if err := s.cosService.DeleteObject(cosPath); err != nil {
				log.Printf("删除 COS 文件失败 [%s]: %v", file.FileID, err)
			}
		}
	}

	return s.store.BatchUpdateStatusByTaskID(taskID, model.FileStatusExpired)
}

// ListTaskFiles 获取任务关联的文件列表
func (s *FileService) ListTaskFiles(taskID string, userID int64, isAdmin bool) ([]model.ReferenceFile, error) {
	files, err := s.store.ListByTaskID(taskID)
	if err != nil {
		return nil, err
	}

	var result []model.ReferenceFile
	for _, f := range files {
		if !isAdmin && f.UserID != userID {
			continue
		}
		result = append(result, f)
	}
	return result, nil
}
