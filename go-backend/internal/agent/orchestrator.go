package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/cloudwego/eino/components/model"

	"github.com/yupi/ai-passage-creator/internal/agent/agents"
	agentContext "github.com/yupi/ai-passage-creator/internal/agent/context"
	"github.com/yupi/ai-passage-creator/internal/agent/parallel"
	"github.com/yupi/ai-passage-creator/internal/agent/tools"
	"github.com/yupi/ai-passage-creator/internal/common"
	"github.com/yupi/ai-passage-creator/internal/config"
	aimodel "github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/service"
)

// ArticleAgentOrchestrator 文章智能体编排器
// 使用 eino 框架编排文章生成流程，支持并行配图生成
// 升级后：取消了独立的 WebSearchAgent，搜索/核查/SEO 作为 ContentAgent 的 Tool
// 升级：支持检查点断点续传
type ArticleAgentOrchestrator struct {
	cfg                    *config.Config
	chatModel              model.ToolCallingChatModel
	agentLogService        *service.AgentLogService
	sseManager             *common.SSEManager
	imageStrategy          *service.ImageServiceStrategy
	checkpointSvc          *service.CheckpointService // 检查点服务
	titleGenerator         Agent
	outlineGenerator       Agent
	contentGenerator       *agents.ContentAgentWithTool // 🔄 升级：ReAct + 3 Tools
	imageAnalyzer          Agent
	parallelImageGenerator Agent
	contentMerger          Agent

	// === 升级：章节并行编排 ===
	chapterOrchestrator *ChapterOrchestrator // 章节并行编排器（Worker Pool）
	chapterMerger       *ContentMergerAgent  // 章节内容合并器
}

// NewArticleAgentOrchestrator 创建文章智能体编排器
func NewArticleAgentOrchestrator(
	cfg *config.Config,
	chatModel model.ToolCallingChatModel,
	agentLogService *service.AgentLogService,
	sseManager *common.SSEManager,
	imageStrategy *service.ImageServiceStrategy,
	searchService *service.WebSearchService,
	checkpointSvc *service.CheckpointService,
	memoryService *service.MemoryService, // [NEW]
) *ArticleAgentOrchestrator {
	// 创建 eino Tools
	webSearchTool := tools.NewWebSearchTool(searchService, sseManager)
	factCheckTool := tools.NewFactCheckTool(chatModel)
	seoTool := tools.NewSEOTool(chatModel)

	return &ArticleAgentOrchestrator{
		cfg:             cfg,
		chatModel:       chatModel,
		agentLogService: agentLogService,
		sseManager:      sseManager,
		imageStrategy:   imageStrategy,
		checkpointSvc:   checkpointSvc,
		titleGenerator:  agents.NewTitleGeneratorAgent(chatModel, agentLogService),
		outlineGenerator: agents.NewOutlineGeneratorAgent(chatModel),
		// 🔄 升级：ContentAgentWithTool 替代原来的 ContentGeneratorAgent + WebSearchAgent
		contentGenerator: agents.NewContentAgentWithTool(
			chatModel, webSearchTool, factCheckTool, seoTool,
			agentLogService, sseManager, memoryService,
		),
		imageAnalyzer:          agents.NewImageAnalyzerAgent(chatModel, agentLogService),
		parallelImageGenerator: parallel.NewParallelImageGenerator(imageStrategy),
		contentMerger:          agents.NewContentMergerAgent(agentLogService),
		// === 升级：章节并行编排 ===
		chapterOrchestrator: NewChapterOrchestrator(
			cfg, chatModel, agentLogService, sseManager, imageStrategy, searchService, checkpointSvc, memoryService,
		),
		chapterMerger: NewContentMergerAgent(agentLogService),
	}
}

// ExecutePhase1 阶段1：生成标题方案
func (o *ArticleAgentOrchestrator) ExecutePhase1(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("阶段1（eino 编排器）：开始生成标题方案, taskId=%s", state.TaskID)

	if err := o.titleGenerator.Execute(ctx, state); err != nil {
		return fmt.Errorf("title generator failed: %w", err)
	}

	o.sendMessage(state.TaskID, map[string]interface{}{
		"type":         common.SSEMsgAgent1Complete,
		"titleOptions": state.TitleOptions,
	})

	log.Printf("阶段1（eino 编排器）：标题方案生成完成, 数量=%d", len(state.TitleOptions))
	return nil
}

// ExecutePhase2 阶段2：生成大纲
func (o *ArticleAgentOrchestrator) ExecutePhase2(ctx context.Context, state *aimodel.ArticleState, streamHandler func(string)) error {
	log.Printf("阶段2（eino 编排器）：开始生成大纲, taskId=%s", state.TaskID)

	ctx = agentContext.WithStreamHandler(ctx, agentContext.StreamHandler(streamHandler))

	if err := o.outlineGenerator.Execute(ctx, state); err != nil {
		return fmt.Errorf("outline generator failed: %w", err)
	}

	o.sendMessage(state.TaskID, map[string]interface{}{
		"type":    common.SSEMsgAgent2Complete,
		"outline": state.Outline.Sections,
	})

	log.Printf("阶段2（eino 编排器）：大纲生成完成, 章节数=%d", len(state.Outline.Sections))
	return nil
}

// ExecutePhase3 阶段3：生成正文+配图
// 🔄 升级：支持章节级并行 + 边写边配图（通过配置开关控制）
func (o *ArticleAgentOrchestrator) ExecutePhase3(ctx context.Context, state *aimodel.ArticleState, streamHandler func(string)) error {
	log.Printf("阶段3（eino 编排器）：开始生成正文+配图, taskId=%s, 章节并行=%v",
		state.TaskID, o.cfg.Generation.ChapterParallelEnabled)

	ctx = agentContext.WithStreamHandler(ctx, agentContext.StreamHandler(streamHandler))

	// 判断是否使用章节并行模式
	if o.cfg.Generation.ChapterParallelEnabled && len(state.Outline.Sections) > 1 {
		return o.executePhase3Parallel(ctx, state)
	}

	// === 降级：传统串行模式（保持向后兼容）===
	return o.executePhase3Serial(ctx, state, streamHandler)
}

// executePhase3Parallel 章节并行模式
func (o *ArticleAgentOrchestrator) executePhase3Parallel(ctx context.Context, state *aimodel.ArticleState) error {
	log.Printf("阶段3（并行编排器）：开始章节并行生成, taskId=%s, 章节数=%d",
		state.TaskID, len(state.Outline.Sections))

	// 通知前端进入章节并行生成阶段
	o.sendMessage(state.TaskID, map[string]interface{}{
		"type":          common.SSEMsgChapterPhaseStart,
		"totalChapters": len(state.Outline.Sections),
		"sections":      state.Outline.Sections,
	})

	// Step 1: 章节并行编排（写正文 + 配图分析 + 配图生成）
	if err := o.chapterOrchestrator.Execute(ctx, state); err != nil {
		return fmt.Errorf("chapter orchestrator failed: %w", err)
	}

	// 通知前端所有章节文字+配图完成
	o.sendMessage(state.TaskID, map[string]interface{}{
		"type": common.SSEMsgAllChaptersDone,
	})

	// Step 2: 合并所有章节
	log.Printf("开始合并章节内容, taskId=%s", state.TaskID)
	if err := o.chapterMerger.Execute(ctx, state); err != nil {
		return fmt.Errorf("content merger failed: %w", err)
	}

	o.sendMessage(state.TaskID, map[string]interface{}{
		"type":        common.SSEMsgMergeComplete,
		"fullContent": state.FullContent,
	})

	// 写入合并检查点
	if o.checkpointSvc != nil {
		_ = o.checkpointSvc.SaveCheckpoint(state.TaskID,
			aimodel.CheckpointMerge,
			map[string]interface{}{
				"fullContent": state.FullContent,
				"images":      state.Images,
			},
			aimodel.CheckpointStatusDone)
	}

	log.Printf("阶段3（并行编排器）：所有阶段完成, 正文长度=%d, 图片数=%d",
		len(state.FullContent), len(state.Images))
	return nil
}

// executePhase3Serial 传统串行模式（保持向后兼容）
func (o *ArticleAgentOrchestrator) executePhase3Serial(ctx context.Context, state *aimodel.ArticleState, streamHandler func(string)) error {
	log.Printf("阶段3（串行模式）：开始生成正文+配图, taskId=%s", state.TaskID)

	// 🔄 升级：ContentAgent 内部集成搜索/核查/SEO Tool（ReAct 自主调用）
	log.Printf("智能体3（eino 编排器）：开始生成正文（ReAct + 3 Tools）, taskId=%s", state.TaskID)
	if err := o.contentGenerator.Execute(ctx, state); err != nil {
		return fmt.Errorf("content generator failed: %w", err)
	}
	o.sendMessage(state.TaskID, map[string]interface{}{
		"type": common.SSEMsgAgent3Complete,
	})

	// 智能体4：分析配图需求
	log.Printf("智能体4（eino 编排器）：开始分析配图需求, taskId=%s", state.TaskID)
	if err := o.imageAnalyzer.Execute(ctx, state); err != nil {
		return fmt.Errorf("image analyzer failed: %w", err)
	}
	o.sendMessage(state.TaskID, map[string]interface{}{
		"type":              common.SSEMsgAgent4Complete,
		"imageRequirements": state.ImageRequirements,
	})

	// 智能体5：并行生成配图
	log.Printf("智能体5（eino 编排器）：开始并行生成配图, taskId=%s", state.TaskID)
	if err := o.parallelImageGenerator.Execute(ctx, state); err != nil {
		return fmt.Errorf("parallel image generator failed: %w", err)
	}
	o.sendMessage(state.TaskID, map[string]interface{}{
		"type":   common.SSEMsgAgent5Complete,
		"images": state.Images,
	})

	// 图文合成
	log.Printf("开始图文合成（eino 编排器）, taskId=%s", state.TaskID)
	if err := o.contentMerger.Execute(ctx, state); err != nil {
		return fmt.Errorf("content merger failed: %w", err)
	}
	o.sendMessage(state.TaskID, map[string]interface{}{
		"type":        common.SSEMsgMergeComplete,
		"fullContent": state.FullContent,
	})

	log.Printf("阶段3（串行模式）：正文+配图生成完成, 正文长度=%d, 图片数=%d",
		len(state.FullContent), len(state.Images))
	return nil
}

// sendMessage 发送 SSE 消息
func (o *ArticleAgentOrchestrator) sendMessage(taskID string, data interface{}) {
	switch v := data.(type) {
	case map[string]interface{}:
		o.sseManager.Send(taskID, v)
	case string:
		var jsonData map[string]interface{}
		if err := json.Unmarshal([]byte(v), &jsonData); err == nil {
			o.sseManager.Send(taskID, jsonData)
		} else {
			o.sseManager.Send(taskID, map[string]interface{}{"message": v})
		}
	default:
		log.Printf("警告：不支持的消息类型: %T", v)
	}
}

// RegenerateSingleChapter 重生成单个章节
func (o *ArticleAgentOrchestrator) RegenerateSingleChapter(ctx context.Context, state *aimodel.ArticleState, sectionIndex int, supplementInfo string) (*aimodel.ChapterResult, error) {
	log.Printf("RegenerateSingleChapter: 开始重生成章节, taskId=%s, section=%d", state.TaskID, sectionIndex)

	if o.chapterOrchestrator == nil {
		return nil, fmt.Errorf("chapter orchestrator not initialized")
	}

	return o.chapterOrchestrator.RegenerateSingleChapter(ctx, state, sectionIndex, supplementInfo)
}
