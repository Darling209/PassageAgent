package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	"github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/mq"
	"github.com/yupi/ai-passage-creator/internal/store"
	"gorm.io/gorm"
)

// ArticleService 文章服务
type ArticleService struct {
	store         *store.ArticleStore
	agentSvc      *ArticleAgentService
	orchestrator  AgentOrchestrator     // 新增：多智能体编排器
	cfg           *config.Config        // 新增：配置对象
	quotaSvc      *QuotaService
	sseManager    *common.SSEManager
	checkpointSvc *CheckpointService    // 检查点服务
	fileService   *FileService          // 文件管理服务
	memorySvc     *MemoryService        // [NEW] 记忆服务
	taskPublisher *mq.Publisher         // [MQ] 任务队列发布器（nil = MQ 不可用，降级裸 goroutine）
	eventSink     mq.EventSink          // [MQ] 事件出口（MQ 或直连通知服务，nil = 不发布）
	redisClient   *redis.Client         // [MQ] 恢复锁用（nil = 不加锁，单实例场景）
	statsInvalidate func()              // [MQ] 统计缓存失效函数（任务终态后调用；nil = 跳过）
}

// AgentOrchestrator 智能体编排器接口（用于依赖注入）
type AgentOrchestrator interface {
	ExecutePhase1(ctx context.Context, state *model.ArticleState) error
	ExecutePhase2(ctx context.Context, state *model.ArticleState, streamHandler func(string)) error
	ExecutePhase3(ctx context.Context, state *model.ArticleState, streamHandler func(string)) error
	// RegenerateSingleChapter 重生成单个章节（含连贯性检查）
	RegenerateSingleChapter(ctx context.Context, state *model.ArticleState, sectionIndex int, supplementInfo string) (*model.ChapterResult, error)
}

// NewArticleService 创建文章服务
func NewArticleService(
	st *store.ArticleStore,
	agentSvc *ArticleAgentService,
	orchestrator AgentOrchestrator,
	cfg *config.Config,
	quotaSvc *QuotaService,
	sseManager *common.SSEManager,
	checkpointSvc *CheckpointService,
	fileService *FileService,
	memorySvc *MemoryService, // [NEW]
) *ArticleService {
	return &ArticleService{
		store:         st,
		agentSvc:      agentSvc,
		orchestrator:  orchestrator,
		cfg:           cfg,
		quotaSvc:      quotaSvc,
		sseManager:    sseManager,
		checkpointSvc: checkpointSvc,
		fileService:   fileService,
		memorySvc:     memorySvc,
	}
}

// SetTaskPublisher [MQ] 注入任务队列发布器（app.go 装配；nil 表示 MQ 不可用）
func (s *ArticleService) SetTaskPublisher(p *mq.Publisher) {
	s.taskPublisher = p
}

// SetEventSink [MQ] 注入事件出口（app.go 装配；nil 表示不发布事件）
func (s *ArticleService) SetEventSink(sink mq.EventSink) {
	s.eventSink = sink
}

// SetRedisClient [MQ] 注入 Redis 客户端（用于恢复任务分布式锁；nil 则不加锁）
func (s *ArticleService) SetRedisClient(c *redis.Client) {
	s.redisClient = c
}

// SetStatsInvalidator [MQ] 注入统计缓存失效函数（任务终态后调用；nil 则跳过）
func (s *ArticleService) SetStatsInvalidator(f func()) {
	s.statsInvalidate = f
}

// dispatchTask [MQ] 投递任务：MQ 可用走队列，不可用降级为裸 goroutine 直接执行
func (s *ArticleService) dispatchTask(msg *mq.TaskMessage) {
	if s.taskPublisher != nil {
		if err := s.taskPublisher.PublishTask(msg); err != nil {
			log.Printf("[MQ] 任务投递失败，降级为直接执行, taskId=%s, type=%s, err=%v", msg.TaskID, msg.TaskType, err)
			go s.executeTask(msg)
		}
		return
	}
	go s.executeTask(msg)
}

// executeTask [MQ] 统一执行入口（消费者 handler 与降级路径共用，避免逻辑重复）
func (s *ArticleService) executeTask(msg *mq.TaskMessage) {
	switch msg.TaskType {
	case mq.TaskPhase1:
		s.ExecutePhase1Async(msg.TaskID, msg.Topic, msg.Style, msg.ReferenceMaterials)
	case mq.TaskPhase2:
		s.ExecutePhase2Async(msg.TaskID)
	case mq.TaskPhase3:
		s.ExecutePhase3Async(msg.TaskID, msg.SupplementInfo, msg.EpisodeToArchive)
	case mq.TaskRegenChapter:
		s.regenerateChapterAsync(msg.TaskID, msg.SectionIndex, msg.SupplementInfo)
	case mq.TaskRegenFull:
		s.ExecutePhase3Async(msg.TaskID, msg.SupplementInfo, msg.EpisodeToArchive)
	default:
		log.Printf("[MQ] 未知任务类型: %s, taskId=%s", msg.TaskType, msg.TaskID)
	}
}

// TaskHandler [MQ] 返回任务消息处理器（供 TaskConsumer 注入，与降级路径共用 executeTask）
func (s *ArticleService) TaskHandler() func(*mq.TaskMessage) error {
	return func(msg *mq.TaskMessage) error {
		s.executeTask(msg)
		return nil
	}
}

// updateStatus [MQ] 更新任务状态；终态（COMPLETED/FAILED）时发布事件到事件总线
// 中间态（PROCESSING 等）不发布事件——进度已由 SSE 实时推送
func (s *ArticleService) updateStatus(taskID string, status string, errMsg *string) {
	_ = s.store.UpdateStatus(taskID, status, errMsg)

	var eventType string
	switch status {
	case model.StatusCompleted:
		eventType = mq.EventTaskCompleted
	case model.StatusFailed:
		eventType = mq.EventTaskFailed
	default:
		return
	}

	// 查询文章补充事件上下文（userId 用于通知路由、title 用于通知文案）
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		log.Printf("[MQ] 事件发布前查询文章失败, taskId=%s, err=%v", taskID, err)
		return
	}
	ev := mq.NewEventMessage(uuid.NewString(), eventType, article.UserID)
	ev.TaskID = taskID
	// 通知文案标题：优先主标题，未生成时回退选题
	title := article.Topic
	if article.MainTitle != nil && *article.MainTitle != "" {
		title = *article.MainTitle
	}
	ev.Payload = map[string]interface{}{
		"title": title,
		"error": errMsg,
	}
	s.publishEvent(ev)

	// 任务终态 → 统计数据变化（今日/本周/成功率等），失效统计缓存
	if s.statsInvalidate != nil {
		s.statsInvalidate()
	}
}

// publishEvent [MQ] 发布事件（eventSink 为 nil 时不发布；失败仅告警不影响主流程）
func (s *ArticleService) publishEvent(ev *mq.EventMessage) {
	if s.eventSink == nil {
		return
	}
	if err := s.eventSink.Publish(ev); err != nil {
		log.Printf("[MQ] 事件发布失败, eventId=%s, type=%s, err=%v", ev.EventID, ev.Type, err)
	}
}

// Create 创建文章任务
func (s *ArticleService) Create(user *model.User, req *model.CreateArticleRequest) (string, error) {
	if req.Topic == "" {
		return "", common.ErrParams.WithMessage("选题不能为空")
	}

	// 处理配图方式（如果用户未选择，给普通用户设置默认的非 VIP 方式）
	finalImageMethods := s.processImageMethods(req.EnabledImageMethods, user)

	// 校验配图方式权限（普通用户不能使用 NANO_BANANA 和 SVG_DIAGRAM）
	if err := s.validateImageMethods(finalImageMethods, user); err != nil {
		return "", err
	}

	// 检查并消耗配额（原子操作）
	if err := s.quotaSvc.CheckAndConsumeQuota(user); err != nil {
		// [MQ] 配额不足快速失败：无任务无阶段，单独发布事件让通知中心提醒（签到/VIP 补充配额）
		s.publishEvent(mq.NewEventMessage(uuid.NewString(), mq.EventQuotaExhausted, user.ID))
		return "", err
	}

	// 生成任务 ID
	taskID := uuid.NewString()

	// 将 enabledImageMethods 转为 JSON（为空时设置为 nil）
	var methodsJSON *string
	if len(finalImageMethods) > 0 {
		methodsBytes, _ := json.Marshal(finalImageMethods)
		methodsStr := string(methodsBytes)
		methodsJSON = &methodsStr
	}

	// 创建文章记录
	article := &model.Article{
		TaskID:              taskID,
		UserID:              user.ID,
		Topic:               req.Topic,
		Style:               req.Style,
		EnabledImageMethods: methodsJSON,
		Status:              model.StatusPending,
		Phase:               model.PhasePending,
		CreateTime:          time.Now(),
	}

	if err := s.store.Create(article); err != nil {
		return "", common.ErrOperation
	}

	// 异步执行阶段1：生成标题方案（经 MQ 任务队列，不可用时降级直接执行）
	s.dispatchTask(&mq.TaskMessage{
		TaskID:   taskID,
		TaskType: mq.TaskPhase1,
		Topic:    req.Topic,
		Style:    req.Style,
	})

	log.Printf("文章任务已创建, taskId=%s, userId=%d, style=%s", taskID, user.ID, req.Style)
	return taskID, nil
}

// CreateWithFiles 创建文章任务（支持参考文件）
func (s *ArticleService) CreateWithFiles(
	user *model.User,
	topic, style string,
	enabledImageMethods []string,
	fileHeaders []*multipart.FileHeader,
) (string, error) {
	if topic == "" {
		return "", common.ErrParams.WithMessage("选题不能为空")
	}

	// 处理配图方式
	finalImageMethods := s.processImageMethods(enabledImageMethods, user)
	if err := s.validateImageMethods(finalImageMethods, user); err != nil {
		return "", err
	}

	// 检查并消耗配额（仅文章生成消耗配额，文件上传不消耗）
	if err := s.quotaSvc.CheckAndConsumeQuota(user); err != nil {
		// [MQ] 配额不足快速失败：无任务无阶段，单独发布事件让通知中心提醒（签到/VIP 补充配额）
		s.publishEvent(mq.NewEventMessage(uuid.NewString(), mq.EventQuotaExhausted, user.ID))
		return "", err
	}

	// 生成任务 ID
	taskID := uuid.NewString()

	// 处理参考文件（上传 COS + 解析）
	var referenceMaterials []model.ReferenceMaterial
	if len(fileHeaders) > 0 && s.fileService != nil {
		materials, err := s.fileService.ProcessUploadedFiles(taskID, user.ID, fileHeaders)
		if err != nil {
			return "", fmt.Errorf("处理参考文件失败: %w", err)
		}
		referenceMaterials = materials
	}

	// 将 enabledImageMethods 转为 JSON
	var methodsJSON *string
	if len(finalImageMethods) > 0 {
		methodsBytes, _ := json.Marshal(finalImageMethods)
		methodsStr := string(methodsBytes)
		methodsJSON = &methodsStr
	}

	// 创建文章记录
	article := &model.Article{
		TaskID:              taskID,
		UserID:              user.ID,
		Topic:               topic,
		Style:               style,
		EnabledImageMethods: methodsJSON,
		Status:              model.StatusPending,
		Phase:               model.PhasePending,
		CreateTime:          time.Now(),
	}

	if err := s.store.Create(article); err != nil {
		return "", common.ErrOperation
	}

	// 异步执行阶段1：生成标题方案（带参考素材，经 MQ 任务队列）
	s.dispatchTask(&mq.TaskMessage{
		TaskID:             taskID,
		TaskType:           mq.TaskPhase1,
		Topic:              topic,
		Style:              style,
		ReferenceMaterials: referenceMaterials,
	})

	log.Printf("文章任务已创建（含参考文件）, taskId=%s, userId=%d, style=%s, files=%d",
		taskID, user.ID, style, len(referenceMaterials))
	return taskID, nil
}

// GetByTaskID 根据任务ID获取文章
func (s *ArticleService) GetByTaskID(taskID string, userID int64, isAdmin bool) (*model.ArticleInfo, error) {
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound.WithMessage("文章不存在")
		}
		return nil, common.ErrSystem
	}

	// 权限校验：只能查看自己的文章（管理员除外）
	if !isAdmin && article.UserID != userID {
		return nil, common.ErrNoAuth
	}

	return article.ToArticleInfo(), nil
}

// ListByPage 分页查询文章列表
func (s *ArticleService) ListByPage(req *model.QueryArticleRequest, userID int64, isAdmin bool) (*model.PageResult, error) {
	// 设置默认值
	if req.PageNum <= 0 {
		req.PageNum = common.DefaultPageNum
	}
	if req.PageSize <= 0 {
		req.PageSize = common.DefaultPageSize
	}
	if req.PageSize > common.MaxPageSize {
		req.PageSize = common.MaxPageSize
	}

	// 非管理员查询时，强制使用当前用户ID
	queryUserID := &userID
	if isAdmin && req.UserID != nil {
		queryUserID = req.UserID
	}

	articles, total, err := s.store.List(queryUserID, req.Status, isAdmin, req.PageNum, req.PageSize)
	if err != nil {
		return nil, common.ErrSystem
	}

	// 转换为响应
	articleInfos := make([]model.ArticleInfo, 0, len(articles))
	for i := range articles {
		if info := articles[i].ToArticleInfo(); info != nil {
			articleInfos = append(articleInfos, *info)
		}
	}

	return &model.PageResult{
		Total:    total,
		Records:  articleInfos,
		PageNum:  req.PageNum,
		PageSize: req.PageSize,
	}, nil
}

// Delete 删除文章
func (s *ArticleService) Delete(id int64, userID int64, isAdmin bool) error {
	article, err := s.store.GetByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound
		}
		return common.ErrSystem
	}

	// 权限校验：只能删除自己的文章（管理员除外）
	if !isAdmin && article.UserID != userID {
		return common.ErrNoAuth
	}

	if err := s.store.Delete(id); err != nil {
		return common.ErrOperation
	}

	return nil
}

// ExecutePhase1Async 阶段1：异步生成标题方案
func (s *ArticleService) ExecutePhase1Async(taskID, topic, style string, referenceMaterials []model.ReferenceMaterial) {
	useOrchestrator := s.cfg.Agent.Orchestrator.Enabled
	log.Printf("阶段1异步任务开始, taskId=%s, topic=%s, style=%s, 使用多智能体编排=%v, 参考文件数=%d",
		taskID, topic, style, useOrchestrator, len(referenceMaterials))

	// 更新状态和阶段
	s.updateStatus(taskID, model.StatusProcessing, nil)
	_ = s.UpdatePhase(taskID, model.PhaseTitleGenerating)

	// 检查是否有图片参考
	hasImageRefs := false
	for _, m := range referenceMaterials {
		if m.FileType == model.FileTypeImage {
			hasImageRefs = true
			break
		}
	}

	// 创建状态对象
	state := &model.ArticleState{
		TaskID:              taskID,
		Topic:               topic,
		Style:               style,
		Phase:               model.PhaseTitleGenerating,
		ReferenceMaterials:  referenceMaterials,
		HasImageReferences:  hasImageRefs,
		StartTime:           time.Now().UnixMilli(),
	}

	// [NEW] 记忆注入：构建 Phase1 记忆上下文
	if s.memorySvc != nil && s.cfg.Memory.Enabled {
		article, _ := s.store.GetByTaskID(taskID)
		if article != nil {
			state.UserID = article.UserID
			memoryText := s.memorySvc.BuildInjectionText(
				context.Background(), article.UserID, taskID, "PHASE1_TITLE",
				true, true, false, s.cfg.Memory.Injection.MaxEpisodic, 0,
			)
			state.MemoryInjection = memoryText
		}
	}

	// 执行智能体1：生成标题方案（根据配置选择执行方式）
	ctx := context.Background()
	var err error
	if useOrchestrator {
		err = s.orchestrator.ExecutePhase1(ctx, state)
	} else {
		err = s.agentSvc.ExecutePhase1(ctx, state)
	}

	if err != nil {
		log.Printf("阶段1异步任务失败, taskId=%s, error=%v", taskID, err)

		// 更新状态为失败
		errMsg := err.Error()
		s.updateStatus(taskID, model.StatusFailed, &errMsg)

		// 推送错误消息
		s.sseManager.Send(taskID, map[string]interface{}{
			"type":    common.SSEMsgError,
			"message": errMsg,
		})
		s.sseManager.Complete(taskID)
		return
	}

	// 保存标题方案到数据库
	if err := s.SaveTitleOptions(taskID, state.TitleOptions); err != nil {
		log.Printf("保存标题方案失败, taskId=%s, error=%v", taskID, err)
		errMsg := "保存标题方案失败"
		s.updateStatus(taskID, model.StatusFailed, &errMsg)
		return
	}

	// 写入检查点：标题方案已完成
	if s.checkpointSvc != nil {
		_ = s.checkpointSvc.SaveCheckpoint(taskID, model.CheckpointTitleOptions,
			state.TitleOptions, model.CheckpointStatusDone)
	}

	// 更新阶段为等待选择标题
	_ = s.UpdatePhase(taskID, model.PhaseTitleSelecting)

	// 推送标题方案生成完成消息
	s.sseManager.Send(taskID, map[string]interface{}{
		"type":         common.SSEMsgTitlesGenerated,
		"titleOptions": state.TitleOptions,
	})

	log.Printf("阶段1异步任务完成, taskId=%s, optionsCount=%d", taskID, len(state.TitleOptions))
}

// ExecutePhase2Async 阶段2：异步生成大纲（用户确认标题后调用）
func (s *ArticleService) ExecutePhase2Async(taskID string) {
	useOrchestrator := s.cfg.Agent.Orchestrator.Enabled
	log.Printf("阶段2异步任务开始, taskId=%s, 使用多智能体编排=%v", taskID, useOrchestrator)

	// 获取文章信息
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		log.Printf("阶段2获取文章失败, taskId=%s, error=%v", taskID, err)
		return
	}

	// 更新阶段
	_ = s.UpdatePhase(taskID, model.PhaseOutlineGenerating)

	// 加载参考素材
	referenceMaterials, hasImageRefs := s.loadReferenceMaterials(taskID)

	// 创建状态对象
	state := &model.ArticleState{
		TaskID:              taskID,
		Style:               article.Style,
		UserDescription:     "",
		Phase:               model.PhaseOutlineGenerating,
		ReferenceMaterials:  referenceMaterials,
		HasImageReferences:  hasImageRefs,
	}

	if article.UserDescription != nil {
		state.UserDescription = *article.UserDescription
	}

	// 设置标题
	state.Title = &model.TitleResult{
		MainTitle: *article.MainTitle,
		SubTitle:  *article.SubTitle,
	}

	// [NEW] 记忆注入：构建 Phase2 记忆上下文
			state.UserID = article.UserID
	if s.memorySvc != nil && s.cfg.Memory.Enabled {
		memoryText := s.memorySvc.BuildInjectionText(
			context.Background(), article.UserID, taskID, "PHASE2_OUTLINE",
			true, true, false, s.cfg.Memory.Injection.MaxEpisodic, 0,
		)
		state.MemoryInjection = memoryText
	}

	// 执行智能体2：生成大纲（根据配置选择执行方式）
	ctx := context.Background()
	if useOrchestrator {
		err = s.orchestrator.ExecutePhase2(ctx, state, func(message string) {
			s.handleStreamMessage(taskID, message)
		})
	} else {
		err = s.agentSvc.ExecutePhase2(ctx, state)
	}

	if err != nil {
		log.Printf("阶段2异步任务失败, taskId=%s, error=%v", taskID, err)

		// 更新状态为失败
		errMsg := err.Error()
		s.updateStatus(taskID, model.StatusFailed, &errMsg)

		// 推送错误消息
		s.sseManager.Send(taskID, map[string]interface{}{
			"type":    common.SSEMsgError,
			"message": errMsg,
		})
		s.sseManager.Complete(taskID)
		return
	}

	// 保存大纲到数据库
	outlineJSON, _ := json.Marshal(state.Outline.Sections)
	outlineStr := string(outlineJSON)
	article.Outline = &outlineStr
	_ = s.store.Update(article)

	// 写入检查点：大纲已完成
	if s.checkpointSvc != nil {
		_ = s.checkpointSvc.SaveCheckpoint(taskID, model.CheckpointOutline,
			state.Outline.Sections, model.CheckpointStatusDone)
	}

	// 更新阶段为等待编辑大纲
	_ = s.UpdatePhase(taskID, model.PhaseOutlineEditing)

	// 推送大纲生成完成消息
	s.sseManager.Send(taskID, map[string]interface{}{
		"type":    common.SSEMsgOutlineGenerated,
		"outline": state.Outline.Sections,
	})

	log.Printf("阶段2异步任务完成, taskId=%s", taskID)
}

// ExecutePhase3Async 阶段3：异步生成正文+配图（用户确认大纲后调用）
// supplementInfo: 重生成场景下的补充信息（为空表示首次生成）
// episodeToArchive: 重生成场景下成功后的记忆归档请求（nil 表示不归档）
func (s *ArticleService) ExecutePhase3Async(taskID string, supplementInfo string, episodeToArchive *model.EpisodeArchiveRequest) {
	useOrchestrator := s.cfg.Agent.Orchestrator.Enabled
	log.Printf("阶段3异步任务开始, taskId=%s, 使用多智能体编排=%v", taskID, useOrchestrator)

	// 获取文章信息
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		log.Printf("阶段3获取文章失败, taskId=%s, error=%v", taskID, err)
		return
	}

	// 加载参考素材
	referenceMaterials, hasImageRefs := s.loadReferenceMaterials(taskID)

	// 更新阶段
	_ = s.UpdatePhase(taskID, model.PhaseContentGenerating)

	// 创建状态对象
	state := &model.ArticleState{
		TaskID:              taskID,
		Style:               article.Style,
		Phase:               model.PhaseContentGenerating,
		ReferenceMaterials:  referenceMaterials,
		HasImageReferences:  hasImageRefs,
		StartTime:           article.CreateTime.UnixMilli(),
	}

	// 从数据库获取允许的配图方式
	if article.EnabledImageMethods != nil && *article.EnabledImageMethods != "" {
		_ = json.Unmarshal([]byte(*article.EnabledImageMethods), &state.EnabledImageMethods)
	}

	// 设置标题
	state.Title = &model.TitleResult{
		MainTitle: *article.MainTitle,
		SubTitle:  *article.SubTitle,
	}

	// 设置大纲
	var outlineSections []model.OutlineSection
	if article.Outline != nil {
		_ = json.Unmarshal([]byte(*article.Outline), &outlineSections)
	}
	state.Outline = &model.OutlineResult{
		Sections: outlineSections,
	}

	// 加载用户补充描述
	state.UserID = article.UserID
	if article.UserDescription != nil {
		state.UserDescription = *article.UserDescription
	}

	// 注入补充信息（重生成场景）
	if supplementInfo != "" {
		if state.UserDescription != "" {
			state.UserDescription = state.UserDescription + "\n\n[用户补充信息] " + supplementInfo
		} else {
			state.UserDescription = "[用户补充信息] " + supplementInfo
		}
	}

	// [NEW] 记忆注入：构建 Phase3 记忆上下文
	if s.memorySvc != nil && s.cfg.Memory.Enabled {
		memoryText := s.memorySvc.BuildInjectionText(
			context.Background(), article.UserID, taskID, "PHASE3_CONTENT",
			true, true, true, s.cfg.Memory.Injection.MaxEpisodic, s.cfg.Memory.Injection.MaxConversation,
		)
		state.MemoryInjection = memoryText
	}

	// 执行智能体3-6：生成正文+配图（根据配置选择执行方式）
	// 多智能体编排模式支持配图并行生成
	ctx := context.Background()
	if useOrchestrator {
		err = s.orchestrator.ExecutePhase3(ctx, state, func(message string) {
			s.handleStreamMessage(taskID, message)
		})
	} else {
		err = s.agentSvc.ExecutePhase3(ctx, state)
	}

	if err != nil {
		log.Printf("阶段3异步任务失败, taskId=%s, error=%v", taskID, err)

		// 更新状态为失败
		errMsg := err.Error()
		s.updateStatus(taskID, model.StatusFailed, &errMsg)

		// 推送错误消息
		s.sseManager.Send(taskID, map[string]interface{}{
			"type":    common.SSEMsgError,
			"message": errMsg,
		})
		s.sseManager.Complete(taskID)
		return
	}

	// 计算统计信息
	generationDurationMs := int(time.Now().UnixMilli() - state.StartTime)
	stats := &model.GenerationStats{
		DurationMs:            generationDurationMs,
		TotalPromptTokens:     state.TotalPromptTokens,
		TotalCompletionTokens: state.TotalCompletionTokens,
		TotalTokens:           state.TotalTokens,
		ToolCalls:             state.ToolCalls,
	}
	if stats.ToolCalls == nil {
		stats.ToolCalls = []model.AgentToolCall{}
	}

	// 保存文章到数据库
	if err := s.saveArticle(taskID, state, stats); err != nil {
		log.Printf("保存文章失败, taskId=%s, error=%v", taskID, err)
		errMsg := "保存文章失败"
		s.updateStatus(taskID, model.StatusFailed, &errMsg)
		return
	}

	// 更新状态为已完成（发布 task.completed 事件）
	s.updateStatus(taskID, model.StatusCompleted, nil)

	// 清理检查点（任务已完成，不再需要）
	if s.checkpointSvc != nil {
		s.checkpointSvc.CleanupCheckpoints(taskID)
	}

	// 推送完成消息（含统计信息）
	s.sseManager.Send(taskID, map[string]interface{}{
		"type":   common.SSEMsgAllComplete,
		"taskId": taskID,
		"stats":  stats,
	})

	// 归档记忆（重生成场景，仅在成功时归档）
	if episodeToArchive != nil && s.memorySvc != nil {
		s.memorySvc.ArchiveEpisode(context.Background(), *episodeToArchive)
	}

	s.sseManager.Complete(taskID)

	log.Printf("阶段3异步任务完成, taskId=%s", taskID)
}

// saveArticle 保存文章到数据库
func (s *ArticleService) saveArticle(taskID string, state *model.ArticleState, stats *model.GenerationStats) error {
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		return err
	}

	outlineJSON, _ := json.Marshal(state.Outline.Sections)
	imagesJSON, _ := json.Marshal(state.Images)
	outlineStr := string(outlineJSON)
	imagesStr := string(imagesJSON)
	now := time.Now()

	article.MainTitle = &state.Title.MainTitle
	article.SubTitle = &state.Title.SubTitle
	article.Outline = &outlineStr
	article.Content = &state.Content
	article.FullContent = &state.FullContent

	// 保存章节独立内容（替换占位符为实际图片）
	if state.ChapterResults != nil && len(state.ChapterResults) > 0 {
		cc := make(map[int]string, len(state.ChapterResults))
		for idx, result := range state.ChapterResults {
			chapterContent := result.ContentWithPlaceholders
			if chapterContent == "" {
				chapterContent = result.Content
			}
			// 替换图片占位符为实际 Markdown 图片
			for _, img := range result.Images {
				if img.PlaceholderID != "" {
					imageMarkdown := fmt.Sprintf("![%s](%s)", img.Description, img.URL)
					chapterContent = strings.ReplaceAll(chapterContent, img.PlaceholderID, imageMarkdown)
				}
			}
			// 清理工具调用 JSON
			chapterContent = sanitizeChapterContent(chapterContent)
			cc[idx] = chapterContent
		}
		ccJSON, _ := json.Marshal(cc)
		ccStr := string(ccJSON)
		article.ChapterContents = &ccStr
	}

	article.Images = &imagesStr
	article.CompletedTime = &now

	// 持久化生成统计
	if stats != nil {
		statsJSON, _ := json.Marshal(stats)
		statsStr := string(statsJSON)
		article.GenerationStats = &statsStr
	}

	return s.store.Update(article)
}

// ConfirmTitle 确认标题并输入补充描述
func (s *ArticleService) ConfirmTitle(taskID, mainTitle, subTitle string, userDescription *string, userID int64, isAdmin bool) error {
	// 获取文章
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound.WithMessage("文章不存在")
		}
		return common.ErrSystem
	}

	// 权限校验
	if !isAdmin && article.UserID != userID {
		return common.ErrNoAuth
	}

	// 校验当前阶段
	if article.Phase != model.PhaseTitleSelecting {
		return common.ErrParams.WithMessage("当前阶段不允许确认标题")
	}

	// 更新标题和用户补充描述
	article.MainTitle = &mainTitle
	article.SubTitle = &subTitle
	article.UserDescription = userDescription

	if err := s.store.Update(article); err != nil {
		return common.ErrOperation
	}


	// 异步执行阶段2：生成大纲（经 MQ 任务队列）
	s.dispatchTask(&mq.TaskMessage{
		TaskID:   taskID,
		TaskType: mq.TaskPhase2,
	})

	return nil
}

// ConfirmOutline 确认大纲
func (s *ArticleService) ConfirmOutline(taskID string, outline []model.OutlineSection, userID int64, isAdmin bool) error {
	// 获取文章
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound.WithMessage("文章不存在")
		}
		return common.ErrSystem
	}

	// 权限校验
	if !isAdmin && article.UserID != userID {
		return common.ErrNoAuth
	}

	// 校验当前阶段
	if article.Phase != model.PhaseOutlineEditing {
		return common.ErrParams.WithMessage("当前阶段不允许确认大纲")
	}

	// 更新大纲
	outlineJSON, _ := json.Marshal(outline)
	outlineStr := string(outlineJSON)
	article.Outline = &outlineStr

	if err := s.store.Update(article); err != nil {
		return common.ErrOperation
	}


	// 异步执行阶段3：生成正文+配图（经 MQ 任务队列）
	s.dispatchTask(&mq.TaskMessage{
		TaskID:   taskID,
		TaskType: mq.TaskPhase3,
	})

	return nil
}

// UpdatePhase 更新阶段
func (s *ArticleService) UpdatePhase(taskID, phase string) error {
	return s.store.UpdatePhase(taskID, phase)
}

// SaveTitleOptions 保存标题方案
func (s *ArticleService) SaveTitleOptions(taskID string, titleOptions []model.TitleOption) error {
	optionsJSON, _ := json.Marshal(titleOptions)
	optionsStr := string(optionsJSON)
	return s.store.UpdateTitleOptions(taskID, optionsStr)
}

// AiModifyOutline AI 修改大纲
func (s *ArticleService) AiModifyOutline(taskID, modifySuggestion string, user *model.User, isAdmin bool) ([]model.OutlineSection, error) {
	// 获取文章
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound.WithMessage("文章不存在")
		}
		return nil, common.ErrSystem
	}

	// 权限校验
	if !isAdmin && article.UserID != user.ID {
		return nil, common.ErrNoAuth
	}

	// 校验 VIP 权限
	if !s.isVipOrAdmin(user) {
		return nil, common.ErrNoAuth.WithMessage("AI 修改大纲功能仅限 VIP 会员使用")
	}

	// 校验当前阶段
	if article.Phase != model.PhaseOutlineEditing {
		return nil, common.ErrParams.WithMessage("当前阶段不允许修改大纲")
	}

	// 解析当前大纲
	var currentOutline []model.OutlineSection
	if article.Outline != nil {
		if err := json.Unmarshal([]byte(*article.Outline), &currentOutline); err != nil {
			return nil, common.ErrSystem.WithMessage("解析大纲失败")
		}
	}

	// 加载参考素材
	refMaterials, _ := s.loadReferenceMaterials(taskID)

	// 调用智能体修改大纲
	ctx := context.Background()
	modifiedOutline, err := s.agentSvc.AiModifyOutline(ctx, taskID, *article.MainTitle, *article.SubTitle, currentOutline, modifySuggestion, refMaterials)
	if err != nil {
		return nil, common.ErrOperation.WithMessage("AI修改大纲失败: " + err.Error())
	}

	return modifiedOutline, nil
}

// handleStreamMessage 处理流式消息
// 解析流式消息并通过 SSE 推送给客户端
func (s *ArticleService) handleStreamMessage(taskID, message string) {
	// 如果消息包含冒号分隔符，说明是流式消息（格式：type:content）
	if strings.Contains(message, ":") {
		parts := strings.SplitN(message, ":", 2)
		if len(parts) == 2 {
			msgType := parts[0]
			content := parts[1]
			s.sseManager.Send(taskID, map[string]interface{}{
				"type":    msgType,
				"content": content,
			})
			return
		}
	}

	// 尝试解析为 JSON
	var jsonData map[string]interface{}
	if err := json.Unmarshal([]byte(message), &jsonData); err == nil {
		s.sseManager.Send(taskID, jsonData)
	} else {
		// 如果解析失败，作为普通消息发送
		s.sseManager.Send(taskID, map[string]interface{}{
			"message": message,
		})
	}
}

// ResumeTask 从检查点恢复任务执行
// 根据当前 Phase 判断从哪个阶段继续，编排器内部自动跳过已完成的章节
func (s *ArticleService) ResumeTask(taskID string, userID int64, isAdmin bool) error {
	// 1. 获取文章
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound.WithMessage("文章不存在")
		}
		return common.ErrSystem
	}

	// 2. 权限校验
	if !isAdmin && article.UserID != userID {
		return common.ErrNoAuth
	}

	// 3. 判断是否可恢复
	if article.Status == model.StatusCompleted {
		return common.ErrParams.WithMessage("该任务已完成，无需恢复")
	}

	if article.Status == model.StatusPending {
		return common.ErrParams.WithMessage("该任务尚未开始，无需恢复")
	}

	// 检查是否有检查点
	if s.checkpointSvc != nil && !s.checkpointSvc.HasAnyCheckpoint(taskID) &&
		article.Status == model.StatusFailed {
		return common.ErrParams.WithMessage("该任务无检查点记录，无法恢复，请重新创建")
	}

	log.Printf("ResumeTask: 开始恢复任务, taskId=%s, phase=%s, status=%s",
		taskID, article.Phase, article.Status)

	// 4. 获取恢复锁（防多实例/并发重复恢复同一任务；锁 TTL 兜底释放）
	// Redis 异常时放行（宁可重复恢复，检查点幂等兜底），不阻塞用户手动恢复
	if s.redisClient != nil {
		lockKey := fmt.Sprintf("mq:resume:%s", taskID)
		ok, lockErr := s.redisClient.SetNX(context.Background(), lockKey, 1, 10*time.Minute).Result()
		if lockErr != nil {
			log.Printf("ResumeTask: 恢复锁获取失败（Redis 异常，继续执行）, taskId=%s, err=%v", taskID, lockErr)
		} else if !ok {
			log.Printf("ResumeTask: 任务正在恢复中，跳过重复恢复, taskId=%s", taskID)
			return common.ErrParams.WithMessage("任务正在恢复中，请稍后重试")
		}
	}

	// 5. 根据阶段决定恢复策略（重新投递到 MQ 任务队列，不可用时降级直接执行）
	switch article.Phase {
	case model.PhaseTitleGenerating, model.PhaseTitleSelecting:
		// 标题阶段失败 → 从头开始
		s.updateStatus(taskID, model.StatusProcessing, nil)
		refMaterials, _ := s.loadReferenceMaterials(taskID)
		s.dispatchTask(&mq.TaskMessage{
			TaskID:             taskID,
			TaskType:           mq.TaskPhase1,
			Topic:              article.Topic,
			Style:              article.Style,
			ReferenceMaterials: refMaterials,
		})

	case model.PhaseOutlineGenerating, model.PhaseOutlineEditing:
		// 标题已生成，大纲阶段 → 从 phase2 继续
		s.updateStatus(taskID, model.StatusProcessing, nil)
		s.dispatchTask(&mq.TaskMessage{
			TaskID:   taskID,
			TaskType: mq.TaskPhase2,
		})

	case model.PhaseContentGenerating:
		// 正文阶段 → 从 phase3 继续（编排器内部检查章节检查点）
		s.updateStatus(taskID, model.StatusProcessing, nil)
		s.dispatchTask(&mq.TaskMessage{
			TaskID:   taskID,
			TaskType: mq.TaskPhase3,
		})

	default:
		return common.ErrParams.WithMessage("未知的任务阶段: " + article.Phase)
	}

	// 推送恢复通知
	s.sseManager.Send(taskID, map[string]interface{}{
		"type":    common.SSEMsgTaskResumed,
		"phase":   article.Phase,
		"message": "任务已从中断点恢复，正在继续生成...",
	})

	log.Printf("ResumeTask: 恢复任务已触发, taskId=%s", taskID)
	return nil
}

// processImageMethods 处理配图方式
// 如果用户未选择，给普通用户设置默认的非 VIP 方式，VIP 和管理员不限制
func (s *ArticleService) processImageMethods(methods []string, user *model.User) []string {
	// 如果用户已选择，直接返回
	if len(methods) > 0 {
		return methods
	}

	// VIP 和管理员：不限制，返回 nil 表示支持所有方式
	if s.isVipOrAdmin(user) {
		return nil
	}

	// 普通用户：返回默认的非 VIP 方式
	return []string{
		common.ImageMethodPexels,
		common.ImageMethodMermaid,
		common.ImageMethodIconify,
		common.ImageMethodEmojiPack,
	}
}

// validateImageMethods 校验配图方式权限
// 普通用户不能使用 NANO_BANANA 和 SVG_DIAGRAM
func (s *ArticleService) validateImageMethods(methods []string, user *model.User) error {
	if len(methods) == 0 {
		return nil
	}

	// VIP 和管理员无限制
	if s.isVipOrAdmin(user) {
		return nil
	}

	// 普通用户限制
	for _, method := range methods {
		if method == common.ImageMethodNanoBanana || method == common.ImageMethodSVGDiagram {
			return common.ErrNoAuth.WithMessage("高级配图功能（AI 生图、SVG 图表）仅限 VIP 会员使用")
		}
	}

	return nil
}

// loadReferenceMaterials 从数据库加载任务的参考素材
func (s *ArticleService) loadReferenceMaterials(taskID string) ([]model.ReferenceMaterial, bool) {
	if s.fileService == nil {
		return nil, false
	}

	files, err := s.fileService.ListTaskFiles(taskID, 0, true) // isAdmin=true 内部使用
	if err != nil {
		log.Printf("加载参考素材失败 [%s]: %v", taskID, err)
		return nil, false
	}

	var materials []model.ReferenceMaterial
	hasImage := false
	for _, f := range files {
		m := model.ReferenceMaterial{
			FileID:   f.FileID,
			FileName: f.FileName,
			FileType: f.FileType,
		}
		if f.FileType == model.FileTypeImage {
			m.ImageURL = f.CosURL
			hasImage = true
		}
		if f.ParsedText != nil {
			m.ParsedText = *f.ParsedText
		}
		materials = append(materials, m)
	}

	return materials, hasImage
}

// isVipOrAdmin 判断是否为 VIP 或管理员
func (s *ArticleService) isVipOrAdmin(user *model.User) bool {
	return user.UserRole == common.AdminRole || user.UserRole == common.VIPRole
}

// RegenerateChapter 重新生成单个章节
func (s *ArticleService) RegenerateChapter(taskID string, sectionIndex int, supplementInfo string, userID int64, isAdmin bool) error {
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		return common.ErrNotFound.WithMessage("文章不存在")
	}
	if !isAdmin && article.UserID != userID {
		return common.ErrNoAuth
	}
	if article.Status != model.StatusCompleted {
		return common.ErrParams.WithMessage("仅已完成文章支持重生成")
	}
	if sectionIndex <= 0 {
		return common.ErrParams.WithMessage("章节索引无效")
	}
	if len([]rune(supplementInfo)) > 5000 {
		return common.ErrParams.WithMessage("补充信息不能超过5000字")
	}
	if article.Outline == nil {
		return common.ErrParams.WithMessage("大纲数据缺失，无法重生成")
	}

	var outline []model.OutlineSection
	if err := json.Unmarshal([]byte(*article.Outline), &outline); err != nil {
		return common.ErrParams.WithMessage("大纲数据解析失败")
	}
	found := false
	for i := range outline {
		if outline[i].Section == sectionIndex {
			found = true
			break
		}
	}
	if !found {
		return common.ErrParams.WithMessage(fmt.Sprintf("章节 %d 不存在", sectionIndex))
	}

	s.recordConversationTurn(taskID, userID, "user", "[章节重生成] section="+strconv.Itoa(sectionIndex)+" "+supplementInfo)

	// 异步重生成（经 MQ 任务队列，不可用时降级直接执行）
	s.dispatchTask(&mq.TaskMessage{
		TaskID:         taskID,
		TaskType:       mq.TaskRegenChapter,
		SectionIndex:   sectionIndex,
		SupplementInfo: supplementInfo,
	})

	return nil
}

// regenerateChapterAsync [MQ] 章节重生成的异步执行体（消费者 handler 调用）
// state 在异步侧从 DB 重建，支持跨进程/跨实例投递
func (s *ArticleService) regenerateChapterAsync(taskID string, sectionIndex int, supplementInfo string) {
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		log.Printf("RegenerateChapter: 加载文章失败, taskId=%s, err=%v", taskID, err)
		return
	}

	state, err := s.rebuildArticleState(article)
	if err != nil {
		log.Printf("RegenerateChapter: 重建文章状态失败, taskId=%s, err=%v", taskID, err)
		return
	}
	state.UserID = article.UserID

	ctx := context.Background()

	// 注入记忆
	if s.memorySvc != nil && s.cfg.Memory.Enabled {
		memoryText := s.memorySvc.BuildInjectionText(
			ctx, article.UserID, taskID, "PHASE3_CONTENT",
			true, true, true,
			s.cfg.Memory.Injection.MaxEpisodic,
			s.cfg.Memory.Injection.MaxConversation,
		)
		state.MemoryInjection = memoryText
	}

	result, err := s.orchestrator.RegenerateSingleChapter(ctx, state, sectionIndex, supplementInfo)
	if err != nil {
		log.Printf("RegenerateChapter: 失败, taskId=%s, section=%d, err=%v", taskID, sectionIndex, err)
		s.sseManager.Send(taskID, map[string]interface{}{
			"type":    common.SSEMsgRegenerationError,
			"section": sectionIndex,
			"message": err.Error(),
		})
		return
	}

	// 发送预览内容（不持久化，等待用户保存确认）
	// result.Content 已由编排器完成占位符→图片替换，直接使用
	newContent := sanitizeChapterContent(result.Content)
	s.sseManager.Send(taskID, map[string]interface{}{
		"type":      common.SSEMsgChapterRegenerated,
		"section":   sectionIndex,
		"content":   newContent,
		"isPreview": true,
	})
	log.Printf("RegenerateChapter: 预览已发送, taskId=%s, section=%d", taskID, sectionIndex)
}

// SaveChapterContent 保存用户确认的章节重生成内容
func (s *ArticleService) SaveChapterContent(taskID string, sectionIndex int, content string, userID int64, isAdmin bool) error {
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		return common.ErrNotFound.WithMessage("文章不存在")
	}
	if !isAdmin && article.UserID != userID {
		return common.ErrNoAuth
	}
	if article.Status != model.StatusCompleted {
		return common.ErrParams.WithMessage("仅已完成文章支持保存章节")
	}
	if article.Outline == nil {
		return common.ErrParams.WithMessage("大纲数据缺失")
	}

	var outline []model.OutlineSection
	if err := json.Unmarshal([]byte(*article.Outline), &outline); err != nil {
		return common.ErrParams.WithMessage("大纲数据解析失败")
	}

	// 更新章节内容
	var chapterContentsMap map[int]string
	if article.ChapterContents != nil {
		json.Unmarshal([]byte(*article.ChapterContents), &chapterContentsMap)
	}
	if chapterContentsMap == nil {
		chapterContentsMap = make(map[int]string)
	}
	chapterContentsMap[sectionIndex] = sanitizeChapterContent(content)
	ccJSON, _ := json.Marshal(chapterContentsMap)
	ccStr := string(ccJSON)

	// 重新合并 FullContent
	fullContent := s.mergeChapterContents(outline, chapterContentsMap)

	// 持久化
	article.ChapterContents = &ccStr
	article.FullContent = &fullContent
	if article.Content == nil || *article.Content == "" {
		article.Content = &fullContent
	}
	if err := s.store.Update(article); err != nil {
		return common.ErrOperation.WithMessage("保存章节失败: " + err.Error())
	}

	// 记忆归档
	s.recordConversationTurn(taskID, userID, "assistant",
		fmt.Sprintf("[章节 %d 已保存] 长度=%d", sectionIndex, len([]rune(content))))
	if s.memorySvc != nil {
		sectionTitle := fmt.Sprintf("章节%d", sectionIndex)
		for _, sec := range outline {
			if sec.Section == sectionIndex {
				sectionTitle = sec.Title
				break
			}
		}
		_ = s.memorySvc.ArchiveEpisode(context.Background(), model.EpisodeArchiveRequest{
			UserID:      userID,
			TaskID:      taskID,
			EpisodeType: model.EpisodeTypeChapterRegen,
			Summary:     fmt.Sprintf("章节%d(%s)重生成已保存", sectionIndex, sectionTitle),
			Importance:  0.7,
		})
	}

	log.Printf("SaveChapterContent: 完成, taskId=%s, section=%d", taskID, sectionIndex)
	return nil
}

// RegenerateFull 重新生成全文（保留大纲）
func (s *ArticleService) RegenerateFull(taskID string, supplementInfo string, userID int64, isAdmin bool) error {
	article, err := s.store.GetByTaskID(taskID)
	if err != nil {
		return common.ErrNotFound.WithMessage("文章不存在")
	}
	if !isAdmin && article.UserID != userID {
		return common.ErrNoAuth
	}
	if article.Status != model.StatusCompleted {
		return common.ErrParams.WithMessage("仅已完成文章支持重生成")
	}

	if len([]rune(supplementInfo)) > 5000 {
		return common.ErrParams.WithMessage("补充信息不能超过5000字")
	}

	s.recordConversationTurn(taskID, userID, "user", "[全文重生成] "+supplementInfo)

	// 清理所有章节级检查点（让 ExecutePhase3Async 重新生成所有章节）
	if s.checkpointSvc != nil {
		var outline []model.OutlineSection
		if article.Outline != nil {
			json.Unmarshal([]byte(*article.Outline), &outline)
		}
		for _, sec := range outline {
			s.checkpointSvc.DeleteCheckpoint(taskID, model.ChapterCheckpointKey(sec.Section, "CONTENT"))
			s.checkpointSvc.DeleteCheckpoint(taskID, model.ChapterCheckpointKey(sec.Section, "IMAGE_REQS"))
			s.checkpointSvc.DeleteCheckpoint(taskID, model.ChapterCheckpointKey(sec.Section, "IMAGES"))
		}
	}

	// 构造记忆归档请求（在 ExecutePhase3Async 成功完成时归档）
	episodeToArchive := &model.EpisodeArchiveRequest{
		UserID:      userID,
		TaskID:      taskID,
		EpisodeType: model.EpisodeTypeFullRegen,
		Summary:     fmt.Sprintf("全文重生成: %s", truncateString(supplementInfo, 200)),
		Importance:  0.8,
	}

	// 重新执行 Phase 3（传入补充信息，不持久化到 UserDescription；经 MQ 任务队列）
	s.dispatchTask(&mq.TaskMessage{
		TaskID:           taskID,
		TaskType:         mq.TaskRegenFull,
		SupplementInfo:   supplementInfo,
		EpisodeToArchive: episodeToArchive,
	})

	log.Printf("RegenerateFull: 已触发, taskId=%s", taskID)
	return nil
}

// rebuildArticleState 从 Article DB 记录重建 ArticleState
func (s *ArticleService) rebuildArticleState(article *model.Article) (*model.ArticleState, error) {
	state := &model.ArticleState{
		TaskID:    article.TaskID,
		Topic:     article.Topic,
		Style:     article.Style,
		Phase:     model.PhaseContentGenerating,
		StartTime: time.Now().UnixMilli(),
	}

	if article.MainTitle != nil {
		state.Title = &model.TitleResult{
			MainTitle: *article.MainTitle,
		}
		if article.SubTitle != nil {
			state.Title.SubTitle = *article.SubTitle
		}
	}

	if article.Outline != nil {
		var sections []model.OutlineSection
		if err := json.Unmarshal([]byte(*article.Outline), &sections); err != nil {
			return nil, err
		}
		state.Outline = &model.OutlineResult{Sections: sections}
	}

	if article.EnabledImageMethods != nil {
		json.Unmarshal([]byte(*article.EnabledImageMethods), &state.EnabledImageMethods)
	}

	// 加载已有的 ChapterResults（用于连贯性检查的前后章节上下文）
	if article.ChapterContents != nil {
		var cc map[int]string
		if err := json.Unmarshal([]byte(*article.ChapterContents), &cc); err == nil {
			state.ChapterResults = make(map[int]*model.ChapterResult)
			for idx, content := range cc {
				sectionTitle := ""
				if state.Outline != nil {
					for _, s := range state.Outline.Sections {
						if s.Section == idx {
							sectionTitle = s.Title
							break
						}
					}
				}
				state.ChapterResults[idx] = &model.ChapterResult{
					Section: idx,
					Title:   sectionTitle,
					Content: content,
					Status:  model.ChapterStatusContentDone,
				}
			}
		}
	}

	// 设置 UserID
	state.UserID = article.UserID

	return state, nil
}

// mergeChapterContents 按大纲顺序合并各章节内容为 FullContent
func (s *ArticleService) mergeChapterContents(outline []model.OutlineSection, chapterContents map[int]string) string {
	var parts []string
	for _, sec := range outline {
		if content, ok := chapterContents[sec.Section]; ok && content != "" {
			parts = append(parts, content)
		}
	}
	return strings.Join(parts, "\n\n")
}

// [NEW] recordConversationTurn - ji yi mo kuai
func (s *ArticleService) recordConversationTurn(taskID string, userID int64, role, content string) {
	if s.memorySvc == nil {
		return
	}
	ctx := context.Background()
	lastIdx, _ := s.memorySvc.GetLastTurnIndex(ctx, taskID)
	_ = s.memorySvc.RecordTurn(ctx, model.MemoryConversation{
		TaskID:    taskID,
		UserID:    userID,
		TurnIndex: lastIdx + 1,
		Role:      role,
		Content:   content,
	})
}

// toolCallJSONPattern 匹配 LLM 输出中夹杂的原始工具调用 JSON
var toolCallJSONPattern = regexp.MustCompile(`\s*\{[^{}]*"type"\s*:\s*"function"[^{}]*"name"\s*:\s*"(web_search|fact_check|seo_optimize)"[^{}]*\}`)

// metaCommentPatterns 匹配 LLM "内心独白"类元文本行
var metaCommentPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^(好的|让我|我先|首先|现在).{0,30}(来写|开始|展开|撰写|生成)`),
	regexp.MustCompile(`^主标题[：:].*`),
	regexp.MustCompile(`^正文[：:][\s]*$`),
	regexp.MustCompile(`^非正文.*`),
	regexp.MustCompile(`^按照推荐工作流程.*`),
}

// sanitizeChapterContent 清理章节内容中的工具调用 JSON、元文本等杂质
func sanitizeChapterContent(content string) string {
	// 1. 去除工具调用 JSON
	content = toolCallJSONPattern.ReplaceAllString(content, "")

	// 2. 如果内容含有 Markdown 标题，截取从第一个 ##  开始的部分
	if idx := strings.Index(content, "\n## "); idx >= 0 {
		content = content[idx+1:]
	} else if strings.HasPrefix(content, "## ") {
		// 内容本身就始于标题，无需处理
	} else if idx := strings.Index(content, "## "); idx > 0 {
		content = content[idx:]
	}

	// 3. 按行清理元文本（"好的我们来写...", "主标题：...", "正文：" 等）
	lines := strings.Split(content, "\n")
	var cleaned []string
	for _, line := range lines {
		skip := false
		for _, pat := range metaCommentPatterns {
			if pat.MatchString(strings.TrimSpace(line)) {
				skip = true
				break
			}
		}
		if !skip {
			cleaned = append(cleaned, line)
		}
	}

	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}
