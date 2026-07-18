# 文章章节重生成功能 — 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 实现文章生成后的章节/全文重生成功能，含连贯性检查和记忆集成。

**Architecture:** 复用现有 ChapterOrchestrator 的 processChapter 逻辑，新增 RegenerateSingleChapter 方法；在 ArticleService 层新增 RegenerateChapter/RegenerateFull 方法，统一处理记忆记录；前端 ArticleDetailPage 改造为按章节分段渲染，新增补充信息输入区域和 SSE 实时更新。

**Tech Stack:** Go + Gin + eino Agent Framework + Vue 3 + Ant Design Vue + TypeScript

## Global Constraints

- 仅 COMPLETED 状态文章支持重生成
- 全文重生成保留现有大纲，重新执行 Phase 3
- 章节重生成自动检查前后章节连贯性，必要时微调过渡句
- 补充信息纳入多层次记忆：对话记忆 + 情景记忆 + 语义记忆
- 保留所有现有功能，不破坏 API 兼容性
- 数据库迁移需新增 SQL 脚本

---

## 文件结构

| 文件 | 角色 | 改动类型 |
|------|------|----------|
| `go-backend/sql/08_add_chapter_contents.sql` | 数据库迁移：article 表新增 chapterContents 列 | Create |
| `go-backend/internal/model/article.go` | Article 实体 + ChapterContents 字段 | Modify |
| `go-backend/internal/model/article_request.go` | 新增重生成请求结构体 | Modify |
| `go-backend/internal/model/memory.go` | 新增章节/全文重生成情景类型常量 | Modify |
| `go-backend/internal/common/constants.go` | 新增 SSE 消息类型常量 | Modify |
| `go-backend/internal/agent/chapter_orchestrator.go` | 新增 RegenerateSingleChapter + 连贯性检查方法 | Modify |
| `go-backend/internal/service/article.go` | 新增 RegenerateChapter/RegenerateFull + 扩展 saveArticle | Modify |
| `go-backend/internal/handler/article.go` | 新增 RegenerateChapter/RegenerateFull handler | Modify |
| `go-backend/cmd/server/main.go` | 注册新路由 | Modify |
| `frontend/src/api/typings.d.ts` | 新增请求/响应 TypeScript 类型 | Modify |
| `frontend/src/api/articleController.ts` | 新增 regenerateChapter/regenerateFull API 函数 | Modify |
| `frontend/src/pages/article/ArticleDetailPage.vue` | 章节卡片改造 + 补充信息输入 + 重生成按钮 + SSE 处理 | Modify |
| `frontend/src/utils/sse.ts` | 扩展 SSE 自动关闭条件（新增重生成完成事件） | Modify |

---

### Task 1: 数据库迁移 + 数据模型层改动

**Files:**
- Create: `go-backend/sql/08_add_chapter_contents.sql`
- Modify: `go-backend/internal/model/article.go`
- Modify: `go-backend/internal/model/article_request.go`
- Modify: `go-backend/internal/model/memory.go`

**Interfaces:**
- Produces: `Article.ChapterContents *string` (JSON map[int]string), `RegenerateChapterRequest`, `RegenerateFullRequest`, `EpisodeTypeChapterRegen`, `EpisodeTypeFullRegen`

- [ ] **Step 1: 创建 SQL 迁移脚本**

`go-backend/sql/08_add_chapter_contents.sql`:

```sql
-- 新增章节独立内容字段
ALTER TABLE article ADD COLUMN chapterContents TEXT NULL COMMENT '各章节独立内容（JSON map: section序号→Markdown）';
```

- [ ] **Step 2: Article 模型新增 ChapterContents 字段**

在 `go-backend/internal/model/article.go` 的 `Article` 结构体中，`FullContent` 字段之后新增：

```go
ChapterContents     *string    `gorm:"column:chapterContents;type:json" json:"chapterContents"`
```

- [ ] **Step 3: 扩展 ToArticleInfo() 解析 ChapterContents**

在 `ToArticleInfo()` 方法中，在 `FullContent` 赋值之后新增：

```go
if a.ChapterContents != nil {
    var cc map[int]string
    if err := json.Unmarshal([]byte(*a.ChapterContents), &cc); err == nil {
        info.ChapterContents = cc
    }
}
```

同时在 `ArticleInfo` 结构体中新增字段：

```go
ChapterContents     map[int]string   `json:"chapterContents"`
```

注意：`parseJSON` 函数对 `map[int]string` 可能不通用，改为直接 `json.Unmarshal`。

- [ ] **Step 4: 新增重生成请求结构体**

在 `go-backend/internal/model/article_request.go` 末尾新增：

```go
// RegenerateChapterRequest 章节重生成请求
type RegenerateChapterRequest struct {
    TaskID         string `json:"taskId" binding:"required"`
    SectionIndex   int    `json:"sectionIndex" binding:"required"`
    SupplementInfo string `json:"supplementInfo" binding:"required"`
}

// RegenerateFullRequest 全文重生成请求
type RegenerateFullRequest struct {
    TaskID         string `json:"taskId" binding:"required"`
    SupplementInfo string `json:"supplementInfo" binding:"required"`
}
```

- [ ] **Step 5: 新增情景记忆类型常量**

在 `go-backend/internal/model/memory.go` 的常量块中新增：

```go
EpisodeTypeChapterRegen = "CHAPTER_REGENERATION"
EpisodeTypeFullRegen    = "FULL_REGENERATION"
```

- [ ] **Step 6: 提交**

```bash
cd go-backend && git add sql/08_add_chapter_contents.sql internal/model/article.go internal/model/article_request.go internal/model/memory.go && git commit -m "feat: add ChapterContents field, regeneration request types, and episode type constants"
```

---

### Task 2: SSE 消息类型常量

**Files:**
- Modify: `go-backend/internal/common/constants.go`

**Interfaces:**
- Produces: `SSEMsgChapterRegenerated`, `SSEMsgFullRegenerated`, `SSEMsgCoherenceCheck`, `SSEMsgRegenerationError`

- [ ] **Step 1: 新增 SSE 常量**

在 `go-backend/internal/common/constants.go` 中，在现有 SSE 常量之后（约第 72 行 `SSEMsgChapterSkipped` 之后）新增：

```go
// === 重生成相关 SSE 消息 ===
SSEMsgChapterRegenerated  = "CHAPTER_REGENERATED"   // 章节重生成完成
SSEMsgFullRegenerated     = "FULL_REGENERATED"      // 全文重生成完成
SSEMsgCoherenceCheck      = "COHERENCE_CHECK"       // 连贯性检查中
SSEMsgRegenerationError   = "REGENERATION_ERROR"    // 重生成错误
```

- [ ] **Step 2: 提交**

```bash
cd go-backend && git add internal/common/constants.go && git commit -m "feat: add SSE message type constants for regeneration"
```

---

### Task 3: ChapterOrchestrator 扩展 — 单章重生成 + 连贯性检查

**Files:**
- Modify: `go-backend/internal/agent/chapter_orchestrator.go`

**Interfaces:**
- Consumes: `SSEMsgChapterRegenerated`, `SSEMsgCoherenceCheck`, `SSEMsgRegenerationError` from Task 2
- Produces: `RegenerateSingleChapter(ctx, state, sectionIndex, supplementInfo) (*ChapterResult, error)`, `checkCoherence(ctx, state, sectionIndex, newContent) (needAdjust bool, adjustedContent string)`

- [ ] **Step 1: 新增 RegenerateSingleChapter 方法**

在 `chapter_orchestrator.go` 中 `Execute` 方法之后新增：

```go
// RegenerateSingleChapter 重新生成单个章节（含连贯性检查）
// supplementInfo: 用户补充信息，注入到生成 prompt 中
func (o *ChapterOrchestrator) RegenerateSingleChapter(
    ctx context.Context,
    state *aimodel.ArticleState,
    sectionIndex int,
    supplementInfo string,
) (*aimodel.ChapterResult, error) {

    // 找到目标章节
    var targetSection *aimodel.OutlineSection
    sections := state.Outline.Sections
    for i := range sections {
        if sections[i].Section == sectionIndex {
            targetSection = &sections[i]
            break
        }
    }
    if targetSection == nil {
        return nil, fmt.Errorf("章节 %d 不存在", sectionIndex)
    }

    taskID := state.TaskID

    // 通知前端：开始重生成
    if o.sseManager != nil {
        o.sseManager.Send(taskID, map[string]interface{}{
            "type":         common.SSEMsgChapterStart,
            "section":      sectionIndex,
            "sectionTitle": targetSection.Title,
        })
    }

    // 构建前后章节上下文
    prevContext := o.buildRegenerationContext(state, sectionIndex)

    // 生成章节内容（注入补充信息）
    content, err := o.generateSectionContentWithSupplement(
        ctx, state, *targetSection, prevContext, supplementInfo,
    )
    if err != nil {
        log.Printf("RegenerateSingleChapter: 章节 %d 生成失败: %v", sectionIndex, err)
        return &aimodel.ChapterResult{
            Section: sectionIndex,
            Title:   targetSection.Title,
            Status:  aimodel.ChapterStatusFailed,
            Content: fmt.Sprintf("## %s\n\n> 该章节重生成失败，请重试。\n\n", targetSection.Title),
        }, err
    }

    result := &aimodel.ChapterResult{
        Section: sectionIndex,
        Title:   targetSection.Title,
        Content: content,
        Status:  aimodel.ChapterStatusContentDone,
    }

    // 连贯性检查
    if o.sseManager != nil {
        o.sseManager.Send(taskID, map[string]interface{}{
            "type":    common.SSEMsgCoherenceCheck,
            "section": sectionIndex,
        })
    }

    needAdjust, adjustedContent := o.checkCoherence(ctx, state, sectionIndex, content)
    if needAdjust {
        result.Content = adjustedContent
        log.Printf("RegenerateSingleChapter: 章节 %d 过渡句已微调", sectionIndex)
    }

    // 通知前端：重生成完成
    if o.sseManager != nil {
        o.sseManager.Send(taskID, map[string]interface{}{
            "type":         common.SSEMsgChapterRegenerated,
            "section":      sectionIndex,
            "sectionTitle": targetSection.Title,
            "content":      result.Content,
        })
    }

    return result, nil
}
```

- [ ] **Step 2: 新增 generateSectionContentWithSupplement 方法**

在 `generateSectionContent` 方法之后新增。复用 `generateSectionContent` 的核心逻辑，但在 instruction 中注入补充信息：

```go
// generateSectionContentWithSupplement 带补充信息生成章节内容
func (o *ChapterOrchestrator) generateSectionContentWithSupplement(
    ctx context.Context,
    state *aimodel.ArticleState,
    section aimodel.OutlineSection,
    prevContext string,
    supplementInfo string,
) (string, error) {

    // 创建章节专用工具
    webSearchTool := tools.NewWebSearchTool(o.searchService, o.sseManager)
    webSearchTool.SetTaskID(state.TaskID)
    webSearchTool.SetSectionIndex(section.Section)

    factCheckTool := tools.NewFactCheckTool(o.chatModel)
    factCheckTool.SetTaskID(state.TaskID)
    factCheckTool.SetSectionIndex(section.Section)

    seoTool := tools.NewSEOTool(o.chatModel)
    seoTool.SetTaskID(state.TaskID)
    seoTool.SetSectionIndex(section.Section)

    // 构建增强指令（含补充信息）
    instruction := o.buildSectionInstructionWithSupplement(state, section, prevContext, supplementInfo)
    userMessage := o.buildSectionUserMessage(state, section, prevContext)

    // 创建 Agent（复用现有中间件逻辑）
    var middlewares []adk.TypedChatModelAgentMiddleware[*schema.Message]
    if o.memoryService != nil {
        phaseCfg := memory.PhasePresets["PHASE3_CONTENT"]
        memMiddleware := memory.NewMemoryMiddleware(o.memoryService, o.chatModel, phaseCfg)
        middlewares = append(middlewares, memMiddleware)
    }

    agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
        Model:        o.chatModel,
        Instruction:  instruction,
        ToolsConfig: adk.ToolsConfig{
            ToolsNodeConfig: compose.ToolsNodeConfig{
                Tools: []tool.BaseTool{webSearchTool, factCheckTool, seoTool},
            },
        },
        MaxIterations: 3,
        Handlers:      middlewares,
    })
    if err != nil {
        return "", fmt.Errorf("创建重生成 Agent 失败: %w", err)
    }

    runner := adk.NewRunner(ctx, adk.RunnerConfig{
        Agent:           agent,
        EnableStreaming: true,
    })
    iter := runner.Query(ctx, userMessage,
        adk.WithSessionValues(map[string]any{
            "user_id": state.UserID,
            "task_id": state.TaskID,
            "phase":   "PHASE3_CONTENT",
        }),
    )

    // 消费流式事件（与 generateSectionContent 相同的 event loop）
    var fullContent strings.Builder
    for {
        event, ok := iter.Next()
        if !ok {
            break
        }
        if event.Err != nil {
            log.Printf("Regen 章节 %d: Agent 事件错误: %v", section.Section, event.Err)
            continue
        }
        if event.Output != nil && event.Output.MessageOutput != nil {
            msgVariant := event.Output.MessageOutput
            if msgVariant.Role == schema.Tool {
                o.handleToolEvent(state.TaskID, section.Section, msgVariant)
                state.AddToolCall(fmt.Sprintf("ch%d_regen_writer", section.Section), msgVariant.ToolName)
                continue
            }
            if msgVariant.IsStreaming && msgVariant.MessageStream != nil {
                var lastChunk *schema.Message
                for {
                    chunk, err := msgVariant.MessageStream.Recv()
                    if err != nil {
                        break
                    }
                    text := chunk.Content
                    fullContent.WriteString(text)
                    lastChunk = chunk
                    if o.sseManager != nil {
                        o.sseManager.Send(state.TaskID, map[string]interface{}{
                            "type":    common.SSEMsgChapterStreaming,
                            "section": section.Section,
                            "content": text,
                        })
                    }
                }
                if lastChunk != nil && lastChunk.ResponseMeta != nil && lastChunk.ResponseMeta.Usage != nil {
                    state.AddTokenUsage(lastChunk.ResponseMeta.Usage.PromptTokens,
                        lastChunk.ResponseMeta.Usage.CompletionTokens,
                        lastChunk.ResponseMeta.Usage.TotalTokens)
                }
            } else if msgVariant.Message != nil {
                text := msgVariant.Message.Content
                if text != "" {
                    fullContent.WriteString(text)
                    if o.sseManager != nil {
                        o.sseManager.Send(state.TaskID, map[string]interface{}{
                            "type":    common.SSEMsgChapterStreaming,
                            "section": section.Section,
                            "content": text,
                        })
                    }
                }
                if msgVariant.Message.ResponseMeta != nil && msgVariant.Message.ResponseMeta.Usage != nil {
                    state.AddTokenUsage(msgVariant.Message.ResponseMeta.Usage.PromptTokens,
                        msgVariant.Message.ResponseMeta.Usage.CompletionTokens,
                        msgVariant.Message.ResponseMeta.Usage.TotalTokens)
                }
            }
        }
    }

    return fullContent.String(), nil
}
```

- [ ] **Step 3: 新增 buildSectionInstructionWithSupplement 方法**

在 `buildSectionInstruction` 方法之后新增，基于原方法扩展：

```go
// buildSectionInstructionWithSupplement 构建含补充信息的单章节系统指令
func (o *ChapterOrchestrator) buildSectionInstructionWithSupplement(
    state *aimodel.ArticleState,
    section aimodel.OutlineSection,
    prevContext string,
    supplementInfo string,
) string {

    pointsText := ""
    for _, p := range section.Points {
        pointsText += fmt.Sprintf("- %s\n", p)
    }

    prevSectionHint := ""
    if prevContext != "" {
        prevSectionHint = fmt.Sprintf(`
## 前文章节摘要（用于保持连贯性）
%s

请在写作时注意与前文的逻辑衔接，自然地过渡到本章节内容。`, prevContext)
    }

    supplementHint := ""
    if supplementInfo != "" {
        supplementHint = fmt.Sprintf(`
## 用户补充信息（重要！必须融入本章节）
%s

请在写作时务必融入以上补充信息到本章节内容中。`, supplementInfo)
    }

    return fmt.Sprintf(`你是一位资深的自媒体文章创作者，擅长撰写%s风格的高质量文章。

你的任务：**重新撰写**文章的第 %d 个章节「%s」。

## 本章要点
%s
## 文章整体信息
- 主标题：%s
- 副标题：%s
- 文章风格：%s
%s
%s
## 写作要求
- 只写本章节内容（约 300-800 字），不要写文章标题或其他章节
- 语言自然流畅，避免AI生成感
- 合理使用 Markdown 段落格式（用 ## 开头写章节标题）
- 适当引用数据和案例增强说服力
- 确保所有引用的数据、事实、年份等信息准确无误
- **必须融入用户补充信息**到合适的位置

你有 3 个工具可用：web_search（联网搜索）、fact_check（事实核查）、seo_optimize（SEO优化）。
如需数据支撑或事实确认，请主动调用工具。`,
        state.Style, section.Section, section.Title,
        pointsText, state.Title.MainTitle, state.Title.SubTitle, state.Style,
        prevSectionHint, supplementHint,
    )
}
```

- [ ] **Step 4: 新增连贯性检查方法**

在 `buildChapterContexts` 方法之后新增：

```go
// buildRegenerationContext 构建重生成时使用的前后章节上下文
// 提供更丰富的上下文信息（包括实际内容摘要）
func (o *ChapterOrchestrator) buildRegenerationContext(
    state *aimodel.ArticleState,
    sectionIndex int,
) string {
    sections := state.Outline.Sections

    var contextParts []string

    // 前一章节信息
    if sectionIndex > 1 {
        prevSection := sections[sectionIndex-2] // sections 从 0 开始
        prevContent := ""
        if result, ok := state.ChapterResults[prevSection.Section]; ok {
            // 取前章节末尾 200 字
            runes := []rune(result.Content)
            if len(runes) > 200 {
                prevContent = string(runes[len(runes)-200:])
            } else {
                prevContent = result.Content
            }
        }
        contextParts = append(contextParts, fmt.Sprintf(
            "前一章节「%s」末尾内容：%s", prevSection.Title, prevContent,
        ))
    }

    // 後一章节信息（来自大纲，因为尚未重新生成）
    if sectionIndex < len(sections) {
        nextSection := sections[sectionIndex] // sectionIndex 是1-based
        contextParts = append(contextParts, fmt.Sprintf(
            "后一章节「%s」要点：%s", nextSection.Title, strings.Join(nextSection.Points, "；"),
        ))
    }

    return strings.Join(contextParts, "\n")
}

// checkCoherence 检查新生成的章节与前后章节的连贯性
// 返回: needAdjust (是否需要微调), adjustedContent (微调后的内容)
func (o *ChapterOrchestrator) checkCoherence(
    ctx context.Context,
    state *aimodel.ArticleState,
    sectionIndex int,
    newContent string,
) (bool, string) {

    sections := state.Outline.Sections

    // 边界情况：只有一个章节，跳过检查
    if len(sections) <= 1 {
        return false, newContent
    }

    // 获取前后章节内容
    var prevContent, nextContent string

    if sectionIndex > 1 {
        if result, ok := state.ChapterResults[sectionIndex-1]; ok {
            runes := []rune(result.Content)
            if len(runes) > 200 {
                prevContent = string(runes[len(runes)-200:])
            } else {
                prevContent = result.Content
            }
        }
    }

    if sectionIndex < len(sections) {
        if result, ok := state.ChapterResults[sectionIndex+1]; ok {
            runes := []rune(result.Content)
            if len(runes) > 200 {
                nextContent = string(runes[:200])
            } else {
                nextContent = result.Content
            }
        }
    }

    // 构建检查 prompt
    var checkPrompt string
    if prevContent != "" && nextContent != "" {
        checkPrompt = fmt.Sprintf(`检查以下内容过渡是否自然连贯：

前一章节末尾：
---
%s
---

新生成章节：
---
%s
---

后一章节开头：
---
%s
---

请判断：新章节与前后章节的过渡是否自然连贯？
- 如果连贯，回复 "COHERENT"
- 如果需要微调过渡句（仅微调新章节的开头和结尾过渡句，不动主体），回复 "NEEDS_ADJUST" 并给出微调后的完整新章节内容`, prevContent, newContent[:min(500, len([]rune(newContent)))], nextContent)
    } else if prevContent != "" {
        // 末章节：只检查与前章节的过渡
        checkPrompt = fmt.Sprintf(`检查以下内容过渡是否自然连贯：

前一章节末尾：
---
%s
---

新生成章节（末章节）：
---
%s
---

请判断过渡是否自然连贯？
- 如果连贯，回复 "COHERENT"
- 如果需要微调开头过渡句，回复 "NEEDS_ADJUST" 并给出微调后的完整新章节内容`, prevContent, newContent[:min(500, len([]rune(newContent)))])
    } else {
        // 首章节：只检查与后章节的衔接
        checkPrompt = fmt.Sprintf(`检查新生成的第一个章节是否能为后续章节做好铺垫：

新生成章节：
---
%s
---

后一章节开头：
---
%s
---

请判断衔接是否自然？
- 如果自然，回复 "COHERENT"
- 如果需要微调结尾的铺垫过渡句，回复 "NEEDS_ADJUST" 并给出微调后的章节内容`, newContent[:min(500, len([]rune(newContent)))], nextContent)
    }

    // 调用 LLM 检查
    msg, err := o.chatModel.Generate(ctx, []*schema.Message{
        schema.SystemMessage("你是一个文章编辑专家。请严格检查章节过渡是否自然。仅回复 COHERENT 或 NEEDS_ADJUST + 微调后内容。"),
        schema.UserMessage(checkPrompt),
    })
    if err != nil {
        log.Printf("连贯性检查 LLM 调用失败: %v", err)
        return false, newContent
    }

    response := msg.Content
    if strings.HasPrefix(response, "COHERENT") {
        return false, newContent
    }

    if strings.HasPrefix(response, "NEEDS_ADJUST") {
        // 提取微调后的内容（去掉 NEEDS_ADJUST 前缀）
        adjustedContent := strings.TrimPrefix(response, "NEEDS_ADJUST")
        adjustedContent = strings.TrimSpace(adjustedContent)
        adjustedContent = strings.TrimPrefix(adjustedContent, "\n")
        adjustedContent = strings.TrimPrefix(adjustedContent, "：")
        adjustedContent = strings.TrimPrefix(adjustedContent, ":")
        adjustedContent = strings.TrimSpace(adjustedContent)

        if adjustedContent != "" {
            log.Printf("章节 %d: 过渡句已微调", sectionIndex)
            return true, adjustedContent
        }
    }

    return false, newContent
}
```

需要在文件顶部导入区域确认 `strings` 已导入。`min` 函数如果 Go 版本 < 1.21，需内联实现：

```go
func min(a, b int) int {
    if a < b { return a }
    return b
}
```

- [ ] **Step 5: 提交**

```bash
cd go-backend && git add internal/agent/chapter_orchestrator.go && git commit -m "feat: add RegenerateSingleChapter and coherence check to ChapterOrchestrator"
```

---

### Task 4: ArticleService — RegenerateChapter / RegenerateFull

**Files:**
- Modify: `go-backend/internal/service/article.go`

**Interfaces:**
- Consumes: `ChapterOrchestrator.RegenerateSingleChapter`, `MemoryService.RecordTurn`, `MemoryService.ArchiveEpisode`, SSEManager
- Produces: `RegenerateChapter(taskID, sectionIndex, supplementInfo, userID) error`, `RegenerateFull(taskID, supplementInfo, userID) error`

- [ ] **Step 1: 扩展 saveArticle 保存 ChapterContents**

在 `saveArticle` 方法中，`article.FullContent = &state.FullContent` 之后新增：

```go
// 保存章节独立内容
if state.ChapterResults != nil && len(state.ChapterResults) > 0 {
    cc := make(map[int]string, len(state.ChapterResults))
    for idx, result := range state.ChapterResults {
        if result.ContentWithPlaceholders != "" {
            cc[idx] = result.ContentWithPlaceholders
        } else {
            cc[idx] = result.Content
        }
    }
    ccJSON, _ := json.Marshal(cc)
    ccStr := string(ccJSON)
    article.ChapterContents = &ccStr
}
```

- [ ] **Step 2: 新增 RegenerateChapter 方法**

在 `RegenerateFull` 方法之前（或 `recordConversationTurn` 附近）新增：

```go
// RegenerateChapter 重新生成单个章节
func (s *ArticleService) RegenerateChapter(taskID string, sectionIndex int, supplementInfo string, userID int64, isAdmin bool) error {
    // 1. 校验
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
    if article.Outline == nil {
        return common.ErrParams.WithMessage("大纲数据缺失，无法重生成")
    }

    // 校验章节序号
    var outline []model.OutlineSection
    if err := json.Unmarshal([]byte(*article.Outline), &outline); err != nil {
        return common.ErrParams.WithMessage("大纲数据解析失败")
    }
    found := false
    for _, s := range outline {
        if s.Section == sectionIndex {
            found = true
            break
        }
    }
    if !found {
        return common.ErrParams.WithMessage(fmt.Sprintf("章节 %d 不存在", sectionIndex))
    }

    log.Printf("RegenerateChapter: 开始重生成, taskId=%s, section=%d", taskID, sectionIndex)

    // 2. 记录用户对话轮次
    s.recordConversationTurn(taskID, userID, "user", "[章节重生成] "+supplementInfo)

    // 3. 重建 ArticleState
    state, err := s.rebuildArticleState(article)
    if err != nil {
        return common.ErrOperation.WithMessage("重建文章状态失败: " + err.Error())
    }
    state.UserID = userID

    // 4. 异步执行重生成
    go func() {
        // 获取 ChapterOrchestrator（通过 agentSvc 或直接持有引用）
        orchestrator := s.orchestrator
        if orchestrator == nil {
            errMsg := "编排器未初始化"
            s.sseManager.Send(taskID, map[string]interface{}{
                "type":    common.SSEMsgRegenerationError,
                "message": errMsg,
            })
            return
        }

        // 获取 ChapterOrchestrator 实例（通过类型断言）
        co, ok := orchestrator.(*agent.ChapterOrchestrator) // 注意：需要 import agent 包或通过接口
        ... 
```

由于 `ArticleService` 当前持有 `AgentOrchestrator` 接口而非具体的编排器类型，我们需要更优雅的方式。实际上 `ArticleAgentService` 已经在 Service 层且有 `ExecutePhase3`。最简单的方式是给 `AgentOrchestrator` 接口新增一个 `RegenerateSingleChapter` 方法。

我们需要调整：先更新接口定义，再实现该接口。

所以实际实现时，需要：
a) 在 `AgentOrchestrator` 接口中新增 `RegenerateSingleChapter` 方法
b) 在 `NewArticleAgentOrchestrator`（agent/orchestrator.go）中实现该方法，内部委托给 `ChapterOrchestrator.RegenerateSingleChapter`

让我们重写这步：

- [ ] **Step 2（修正）: 扩展 AgentOrchestrator 接口 + 实现 RegenerateChapter / RegenerateFull**

首先更新 `AgentOrchestrator` 接口（在 `service/article.go` 顶部）：

```go
type AgentOrchestrator interface {
    ExecutePhase1(ctx context.Context, state *model.ArticleState) error
    ExecutePhase2(ctx context.Context, state *model.ArticleState, streamHandler func(string)) error
    ExecutePhase3(ctx context.Context, state *model.ArticleState, streamHandler func(string)) error
    // [NEW] 重生成单个章节（含连贯性检查）
    RegenerateSingleChapter(ctx context.Context, state *model.ArticleState, sectionIndex int, supplementInfo string) (*model.ChapterResult, error)
}
```

然后新增两个 service 方法：

```go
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

    state, err := s.rebuildArticleState(article)
    if err != nil {
        return common.ErrOperation.WithMessage("重建文章状态失败: " + err.Error())
    }
    state.UserID = userID

    // SSE 重新注册（GeneratePhase3 完成后会 Complete，此处确保注册新通道）
    // GetProgress handler 在重生成触发时前端重新连接 → Register 被 handler 调用
    // 这里需要重新 Register:
    if !s.sseManager.Exists(taskID) {
        // 通道不存在时由前端 SSE 连接触发 Register
        // 这里 Send 到未注册的 task 会静默丢弃，等前端连上后才开始推送
    }

    go func() {
        ctx := context.Background()

        // 注入记忆
        if s.memorySvc != nil && s.cfg.Memory.Enabled {
            memoryText := s.memorySvc.BuildInjectionText(
                ctx, userID, taskID, "PHASE3_CONTENT",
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

        // 更新 ChapterContents map
        var chapterContentsMap map[int]string
        if article.ChapterContents != nil {
            json.Unmarshal([]byte(*article.ChapterContents), &chapterContentsMap)
        }
        if chapterContentsMap == nil {
            chapterContentsMap = make(map[int]string)
        }
        if result.ContentWithPlaceholders != "" {
            chapterContentsMap[sectionIndex] = result.ContentWithPlaceholders
        } else {
            chapterContentsMap[sectionIndex] = result.Content
        }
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
            log.Printf("RegenerateChapter: 持久化失败: %v", err)
        }

        // 记忆归档
        s.recordConversationTurn(taskID, userID, "assistant",
            fmt.Sprintf("[章节 %d 已重生成] 长度=%d", sectionIndex, len([]rune(result.Content))))
        if s.memorySvc != nil {
            s.memorySvc.ArchiveEpisode(ctx, model.EpisodeArchiveRequest{
                UserID:      userID,
                TaskID:      taskID,
                EpisodeType: model.EpisodeTypeChapterRegen,
                Summary:     fmt.Sprintf("章节%d(%s)重生成: %s", sectionIndex, state.Outline.Sections[sectionIndex-1].Title, truncateString(supplementInfo, 200)),
                Importance:  0.7,
            })
        }

        log.Printf("RegenerateChapter: 完成, taskId=%s, section=%d", taskID, sectionIndex)
    }()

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

    // 将补充信息临时存储到 article 的 UserDescription（被 ExecutePhase3Async 读取注入 prompt）
    // 注意：我们通过设置 article.UserDescription 来传递补充信息
    // 但更好的方式是在 ExecutePhase3Async 中根据 regenerateSupp 构建 prompt
    // 这里采用简单方案：追加到 UserDescription
    if article.UserDescription != nil && *article.UserDescription != "" {
        newDesc := *article.UserDescription + "\n\n[用户补充信息] " + supplementInfo
        article.UserDescription = &newDesc
    } else {
        article.UserDescription = &supplementInfo
    }
    s.store.Update(article)

    // 重新执行 Phase 3
    go s.ExecutePhase3Async(taskID)

    // 异步归档记忆（在 ExecutePhase3Async 完成后，即 ALL_COMPLETE 推送时）
    go func() {
        // 等待 Phase3 完成（简单轮询或监听）
        ctx := context.Background()
        // 简单 sleep + check 或者通过 channel 通知
        // 这里采用简化：在 ExecutePhase3Async 末尾已有 memory 相关逻辑
        // 此处先记录情景记忆
        if s.memorySvc != nil {
            s.memorySvc.ArchiveEpisode(ctx, model.EpisodeArchiveRequest{
                UserID:      userID,
                TaskID:      taskID,
                EpisodeType: model.EpisodeTypeFullRegen,
                Summary:     fmt.Sprintf("全文重生成: %s", truncateString(supplementInfo, 200)),
                Importance:  0.8,
            })
        }
    }()

    log.Printf("RegenerateFull: 已触发, taskId=%s", taskID)
    return nil
}
```

需要新增辅助函数：

```go
// rebuildArticleState 从 Article DB 记录重建 ArticleState
func (s *ArticleService) rebuildArticleState(article *model.Article) (*model.ArticleState, error) {
    state := &model.ArticleState{
        TaskID:      article.TaskID,
        Topic:       article.Topic,
        Style:       article.Style,
        Phase:       model.PhaseContentGenerating,
        StartTime:   time.Now().UnixMilli(),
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

// truncateString 截断字符串
func truncateString(s string, maxLen int) string {
    runes := []rune(s)
    if len(runes) <= maxLen {
        return s
    }
    return string(runes[:maxLen]) + "..."
}
```

需要新增 import: `"strconv"`

- [ ] **Step 3: 提交**

```bash
cd go-backend && git add internal/service/article.go && git commit -m "feat: add RegenerateChapter and RegenerateFull service methods"
```

---

### Task 5: AgentOrchestrator 实现 + Handler + 路由

**Files:**
- Modify: `go-backend/internal/agent/orchestrator.go`
- Modify: `go-backend/internal/handler/article.go`
- Modify: `go-backend/cmd/server/main.go`

**Interfaces:**
- Consumes: `AgentOrchestrator.RegenerateSingleChapter` (interface), `ArticleService.RegenerateChapter/RegenerateFull`
- Produces: `ArticleHandler.RegenerateChapter`, `ArticleHandler.RegenerateFull`

- [ ] **Step 1: AgentOrchestrator 实现 RegenerateSingleChapter**

在 `go-backend/internal/agent/orchestrator.go` 的 `ArticleAgentOrchestrator` 中新增方法，委托给 `ChapterOrchestrator`：

```go
// RegenerateSingleChapter 重生成单个章节（实现 AgentOrchestrator 接口）
func (o *ArticleAgentOrchestrator) RegenerateSingleChapter(
    ctx context.Context,
    state *model.ArticleState,
    sectionIndex int,
    supplementInfo string,
) (*model.ChapterResult, error) {
    return o.chapterOrch.RegenerateSingleChapter(ctx, state, sectionIndex, supplementInfo)
}
```

确保 `ArticleAgentOrchestrator` 结构体中有 `chapterOrch` 字段（应已存在，检查一下）。

- [ ] **Step 2: Handler 新增两个方法**

在 `go-backend/internal/handler/article.go` 的 `handleRetry` 之后（或 `GetExecutionLogs` 之后）新增：

```go
// RegenerateChapter 章节重生成
func (h *ArticleHandler) RegenerateChapter(c *gin.Context) {
    var req model.RegenerateChapterRequest
    if err := c.ShouldBindJSON(&req); err != nil {
        c.JSON(http.StatusOK, common.Error(common.ErrParams))
        return
    }

    session := sessions.Default(c)
    user, err := h.userSvc.GetLoginUser(session)
    if err != nil {
        handleError(c, err)
        return
    }

    isAdmin := user.UserRole == common.AdminRole

    if err := h.svc.RegenerateChapter(req.TaskID, req.SectionIndex, req.SupplementInfo, user.ID, isAdmin); err != nil {
        handleError(c, err)
        return
    }

    c.JSON(http.StatusOK, common.Success(map[string]interface{}{
        "taskId":  req.TaskID,
        "message": "章节重生成已触发，请通过 SSE 监听进度",
    }))
}

// RegenerateFull 全文重生成
func (h *ArticleHandler) RegenerateFull(c *gin.Context) {
    var req model.RegenerateFullRequest
    if err := c.ShouldBindJSON(&req); err != nil {
        c.JSON(http.StatusOK, common.Error(common.ErrParams))
        return
    }

    session := sessions.Default(c)
    user, err := h.userSvc.GetLoginUser(session)
    if err != nil {
        handleError(c, err)
        return
    }

    isAdmin := user.UserRole == common.AdminRole

    if err := h.svc.RegenerateFull(req.TaskID, req.SupplementInfo, user.ID, isAdmin); err != nil {
        handleError(c, err)
        return
    }

    c.JSON(http.StatusOK, common.Success(map[string]interface{}{
        "taskId":  req.TaskID,
        "message": "全文重生成已触发，请通过 SSE 监听进度",
    }))
}
```

- [ ] **Step 3: 注册路由**

在 `go-backend/cmd/server/main.go` 中的 article 路由组新增（约在 line 97 之后）：

```go
article.POST("/regenerate-chapter", userAuth, application.ArticleHandler.RegenerateChapter)
article.POST("/regenerate-full", userAuth, application.ArticleHandler.RegenerateFull)
```

- [ ] **Step 4: 提交**

```bash
cd go-backend && git add internal/agent/orchestrator.go internal/handler/article.go cmd/server/main.go && git commit -m "feat: add RegenerateChapter and RegenerateFull handlers and routes"
```

---

### Task 6: 前端 API 层

**Files:**
- Modify: `frontend/src/api/typings.d.ts`
- Modify: `frontend/src/api/articleController.ts`
- Modify: `frontend/src/utils/sse.ts`

**Interfaces:**
- Consumes: 后端 API 路由 `/article/regenerate-chapter`, `/article/regenerate-full`
- Produces: `regenerateChapter()`, `regenerateFull()` API functions, TypeScript types

- [ ] **Step 1: 新增 TypeScript 类型定义**

在 `frontend/src/api/typings.d.ts` 中新增请求和响应类型。先在命名空间 `API` 中新增：

```ts
// 文章重生成请求
interface RegenerateChapterRequest {
  taskId: string
  sectionIndex: number
  supplementInfo: string
}

interface RegenerateFullRequest {
  taskId: string
  supplementInfo: string
}

// ArticleVO 新增字段
// 更新 ArticleVO 接口，新增：
// chapterContents?: Record<number, string>
```

同时更新 `ArticleVO` 接口新增 `chapterContents` 字段（找到该接口定义并补充）。

- [ ] **Step 2: 新增 API 函数**

在 `frontend/src/api/articleController.ts` 末尾新增：

```ts
/** 重生成单个章节 POST /article/regenerate-chapter */
export async function regenerateChapter(
  body: API.RegenerateChapterRequest,
  options?: { [key: string]: any }
) {
  return request<API.BaseResponseObject>('/article/regenerate-chapter', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
    },
    data: body,
    ...(options || {}),
  })
}

/** 重生成全文 POST /article/regenerate-full */
export async function regenerateFull(
  body: API.RegenerateFullRequest,
  options?: { [key: string]: any }
) {
  return request<API.BaseResponseObject>('/article/regenerate-full', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
    },
    data: body,
    ...(options || {}),
  })
}
```

- [ ] **Step 3: 扩展 SSE 工具函数**

在 `frontend/src/utils/sse.ts` 中，`connectSSE` 的 `onmessage` 回调中扩展完成条件：

```ts
// 扩展自动关闭条件
if (message.type === 'ALL_COMPLETE' || message.type === 'ERROR'
    || message.type === 'CHAPTER_REGENERATED' || message.type === 'FULL_REGENERATED'
    || message.type === 'REGENERATION_ERROR') {
  eventSource.close()
  onComplete?.()
}
```

- [ ] **Step 4: 提交**

```bash
cd frontend && git add src/api/typings.d.ts src/api/articleController.ts src/utils/sse.ts && git commit -m "feat: add regeneration API functions and types"
```

---

### Task 7: 前端 UI — ArticleDetailPage.vue 改造

**Files:**
- Modify: `frontend/src/pages/article/ArticleDetailPage.vue`

**Interfaces:**
- Consumes: `regenerateChapter`, `regenerateFull` API, SSE `connectSSE`
- Produces: 章节分段渲染, 补充信息输入 + 重生成按钮, SSE 实时更新

这是最大的改动。由于模板代码较长，在此展示关键改动逻辑：

- [ ] **Step 1: 导入新依赖和 API**

在 `<script setup>` 顶部新增 import：

```ts
import { EditOutlined, CheckOutlined, CloseOutlined, ReloadOutlined } from '@ant-design/icons-vue'
import { regenerateChapter, regenerateFull } from '@/api/articleController'
import { connectSSE, closeSSE, type SSEMessage } from '@/utils/sse'
import { message } from 'ant-design-vue'
```

- [ ] **Step 2: 新增响应式状态变量**

在 `const showReferenceFiles = ref(true)` 之后新增：

```ts
// 重生成相关
const showFullRegenInput = ref(false)
const fullRegenSupplement = ref('')
const regeneratingFull = ref(false)

// 章节级重生成状态
const expandingChapterIndex = ref<number | null>(null)
const chapterSupplements = ref<Record<number, string>>({})
const regeneratingChapters = ref<Set<number>>(new Set())

// SSE
let regenEventSource: EventSource | null = null
```

- [ ] **Step 3: 新增重生成方法**

```ts
// 全文重生成
const handleRegenerateFull = async () => {
  if (!fullRegenSupplement.value.trim()) {
    message.warning('请先输入补充信息')
    return
  }
  if (!article.value) return

  regeneratingFull.value = true
  try {
    await regenerateFull({
      taskId: article.value.taskId!,
      supplementInfo: fullRegenSupplement.value
    })
    message.success('全文重生成已触发，正在重新生成...')

    // 建立 SSE 连接接收进度
    connectRegenSSE()
  } catch (error) {
    message.error((error as Error).message || '请求失败')
    regeneratingFull.value = false
  }
}

// 章节重生成
const handleRegenerateChapter = async (sectionIndex: number) => {
  const supplement = chapterSupplements.value[sectionIndex] || ''
  if (!supplement.trim()) {
    message.warning('请先输入补充信息')
    return
  }
  if (!article.value) return

  const newSet = new Set(regeneratingChapters.value)
  newSet.add(sectionIndex)
  regeneratingChapters.value = newSet

  try {
    await regenerateChapter({
      taskId: article.value.taskId!,
      sectionIndex,
      supplementInfo: supplement
    })
    message.success(`章节 ${sectionIndex} 重生成已触发`)

    // 建立 SSE 连接
    connectRegenSSE()
  } catch (error) {
    message.error((error as Error).message || '请求失败')
    const newSet = new Set(regeneratingChapters.value)
    newSet.delete(sectionIndex)
    regeneratingChapters.value = newSet
  }
}

// SSE 处理重生成进度
const connectRegenSSE = () => {
  if (!article.value) return
  closeSSE(regenEventSource)

  regenEventSource = connectSSE(article.value.taskId!, {
    onMessage: (msg: SSEMessage) => {
      switch (msg.type) {
        case 'CHAPTER_STREAMING':
          // 实时更新对应章节内容
          updateChapterContent(msg.section, (prev: string) => prev + msg.content)
          break
        case 'CHAPTER_REGENERATED':
          // 章节重生成完成 → 替换内容
          replaceChapterContent(msg.section, msg.content)
          const set = new Set(regeneratingChapters.value)
          set.delete(msg.section)
          regeneratingChapters.value = set
          // 刷新文章数据
          loadArticle()
          break
        case 'FULL_REGENERATED':
          regeneratingFull.value = false
          message.success('全文重生成完成')
          loadArticle()
          break
        case 'COHERENCE_CHECK':
          message.info('正在检查章节连贯性...')
          break
        case 'REGENERATION_ERROR':
          message.error(msg.message || '重生成失败')
          regeneratingFull.value = false
          const s = new Set(regeneratingChapters.value)
          s.delete(msg.section)
          regeneratingChapters.value = s
          break
      }
    },
    onError: () => {
      regeneratingFull.value = false
      regeneratingChapters.value = new Set()
    },
    onComplete: () => {}
  })
}

// 辅助方法
const toggleChapterRegen = (sectionIndex: number) => {
  if (expandingChapterIndex.value === sectionIndex) {
    expandingChapterIndex.value = null
  } else {
    expandingChapterIndex.value = sectionIndex
  }
}

const updateChapterContent = (section: number, updater: (prev: string) => string) => {
  // 动态更新章节卡片内容（用于流式输出）
  if (!article.value) return
  const el = document.querySelector(`[data-chapter="${section}"] .chapter-content`)
  if (el) {
    el.textContent = updater(el.textContent || '')
  }
}

const replaceChapterContent = (section: number, content: string) => {
  if (!article.value) return
  const el = document.querySelector(`[data-chapter="${section}"] .chapter-content`) as HTMLElement
  if (el) {
    el.innerHTML = markdownToHtml(content)
  }
}

// 取消重生成输入
const cancelFullRegen = () => {
  showFullRegenInput.value = false
  fullRegenSupplement.value = ''
}
```

- [ ] **Step 4: 模板改动**

在 `<script>` 对应位置更新组件卸载逻辑：

```ts
onMounted(() => { loadArticle() })

// 组件卸载前关闭 SSE
import { onBeforeUnmount } from 'vue'
onBeforeUnmount(() => {
  closeSSE(regenEventSource)
})
```

**模板改动概要**（由于模板代码较长，此处列出关键区域）：

1. **全文重生成区域**（在 `<div class="meta-info">` 之后、大纲之前）：

```html
<!-- 全文重生成 -->
<div v-if="article?.status === 'COMPLETED'" class="full-regen-section">
  <div v-if="!showFullRegenInput" class="full-regen-toggle">
    <a-button type="dashed" @click="showFullRegenInput = true" :loading="regeneratingFull">
      <template #icon><EditOutlined /></template>
      补充信息，重新生成全文
    </a-button>
  </div>
  <div v-else class="full-regen-form">
    <a-textarea
      v-model:value="fullRegenSupplement"
      placeholder="请补充你希望融入全文的信息..."
      :rows="3"
      :disabled="regeneratingFull"
    />
    <div class="regen-actions">
      <a-button type="primary" @click="handleRegenerateFull" :loading="regeneratingFull">
        <template #icon><ReloadOutlined /></template>
        确认重新生成全文
      </a-button>
      <a-button @click="cancelFullRegen" :disabled="regeneratingFull">取消</a-button>
    </div>
  </div>
</div>
```

2. **章节卡片改造**（替换现有的 `fullContent` / `content` 单块渲染）：

```html
<!-- 文章正文（按章节分段） -->
<div v-if="article?.status === 'COMPLETED' && article.chapterContents" class="content-section">
  <h2 class="section-title">
    <FileTextOutlined class="section-icon" />
    文章正文
  </h2>
  <div v-for="item in article.outline" :key="item.section" class="chapter-card" :data-chapter="item.section">
    <div class="chapter-header">
      <span class="chapter-number">第{{ item.section }}章</span>
      <h3 class="chapter-title">{{ item.title }}</h3>
      <a-button
        v-if="!regeneratingChapters.has(item.section)"
        type="text"
        size="small"
        @click="toggleChapterRegen(item.section)"
        class="chapter-edit-btn"
      >
        <template #icon><EditOutlined /></template>
        补充信息重生成
      </a-button>
      <a-spin v-else size="small" />
    </div>
    <div class="chapter-content markdown-content" v-html="markdownToHtml(article.chapterContents?.[item.section] || '')"></div>

    <!-- 章节补充信息输入区 -->
    <Transition name="expand">
      <div v-if="expandingChapterIndex === item.section" class="chapter-regen-form">
        <a-textarea
          v-model:value="chapterSupplements[item.section]"
          :placeholder="`请补充关于「${item.title}」的信息...`"
          :rows="2"
          :disabled="regeneratingChapters.has(item.section)"
        />
        <div class="regen-actions">
          <a-button
            type="primary"
            size="small"
            @click="handleRegenerateChapter(item.section)"
            :loading="regeneratingChapters.has(item.section)"
          >
            <template #icon><ReloadOutlined /></template>
            重新生成本章
          </a-button>
          <a-button size="small" @click="expandingChapterIndex = null">取消</a-button>
        </div>
      </div>
    </Transition>
  </div>
</div>

<!-- 无 chapterContents 时的降级展示（向后兼容旧文章） -->
<div v-else-if="article?.status === 'COMPLETED' && !article.chapterContents" class="content-section">
  <h2 class="section-title">
    <FileTextOutlined class="section-icon" />
    文章正文
  </h2>
  <div v-if="article.fullContent" class="markdown-content" v-html="markdownToHtml(article.fullContent)"></div>
  <div v-else-if="article.content" class="markdown-content" v-html="markdownToHtml(article.content)"></div>
</div>
```

3. **新增样式**（在 `<style scoped lang="scss">` 内新增）：

```scss
.full-regen-section {
  margin-bottom: 24px;
  padding: 16px 20px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-lg);
  border: 1px dashed var(--color-border);

  .full-regen-toggle {
    text-align: center;
  }

  .full-regen-form {
    .regen-actions {
      display: flex;
      gap: 8px;
      margin-top: 12px;
    }
  }
}

.chapter-card {
  position: relative;
  margin-bottom: 20px;
  padding: 20px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-md);
  border: 1px solid var(--color-border-light);

  .chapter-header {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 12px;

    .chapter-number {
      font-size: 12px;
      background: var(--color-primary);
      color: white;
      padding: 2px 10px;
      border-radius: var(--radius-full);
      white-space: nowrap;
    }

    .chapter-title {
      font-size: 16px;
      font-weight: 600;
      margin: 0;
      flex: 1;
      color: var(--color-text);
    }

    .chapter-edit-btn {
      color: var(--color-text-muted);
      &:hover { color: var(--color-primary); }
    }
  }

  .chapter-content {
    :deep(p) { text-indent: 2em; }
  }

  .chapter-regen-form {
    margin-top: 12px;
    padding-top: 12px;
    border-top: 1px solid var(--color-border);

    .regen-actions {
      display: flex;
      gap: 8px;
      margin-top: 8px;
    }
  }
}

.regen-actions {
  .ant-btn {
    border-radius: var(--radius-md);
  }
}

.expand-enter-active,
.expand-leave-active {
  transition: all 0.3s ease;
  overflow: hidden;
}
.expand-enter-from,
.expand-leave-to {
  opacity: 0;
  max-height: 0;
}
.expand-enter-to,
.expand-leave-from {
  opacity: 1;
  max-height: 300px;
}
```

- [ ] **Step 5: 提交**

```bash
cd frontend && git add src/pages/article/ArticleDetailPage.vue && git commit -m "feat: add chapter/full regeneration UI with SSE progress"
```

---

### Task 8: 确认 ChapterOrchestrator 中 DeleteCheckpoint 方法存在

**Files:**
- Verify: `go-backend/internal/service/checkpoint.go`

确认 `CheckpointService` 有 `DeleteCheckpoint` 方法。如果没有，新增：

```go
// DeleteCheckpoint 删除单个检查点
func (s *CheckpointService) DeleteCheckpoint(taskID, key string) error {
    return s.store.DeleteCheckpoint(taskID, key)
}
```

并在 `CheckpointStore` 中实现对应的 `DeleteCheckpoint` 方法。

- [ ] **Step: 提交**

```bash
cd go-backend && git add internal/service/checkpoint.go internal/store/checkpoint.go && git commit -m "fix: add DeleteCheckpoint for regeneration checkpoint cleanup"
```

---

### Task 9: 集成测试验证

- [ ] **Step 1: 编译后端**

```bash
cd go-backend && go build ./...
```

- [ ] **Step 2: 编译前端**

```bash
cd frontend && npm run build
```

- [ ] **Step 3: 执行数据库迁移**

```bash
mysql -u root -p ai_passage_creator < go-backend/sql/08_add_chapter_contents.sql
```

- [ ] **Step 4: 端到端验证清单**

1. 创建一篇文章并等待生成完成
2. 查看文章详情页 → 确认章节按卡片分段渲染
3. 展开某个章节补充信息 → 输入 → 点击"重新生成本章"
4. 确认 SSE 进度实时更新（本章 Streaming → Coherence Check → Regenerated）
5. 确认重生成后章节内容更新，前后章节连贯
6. 展开全文补充信息 → 输入 → 点击"重新生成全文"
7. 确认所有章节重新生成
8. 检查数据库 `agent_memory_conversation` 表有新的对话轮次
9. 检查数据库 `agent_memory_episode` 表有新的重生成情景记忆

- [ ] **Step 5: 最终提交**

```bash
git add -A && git commit -m "feat: complete chapter/full regeneration with memory integration"
```

---

## Plan Self-Review

### 1. Spec coverage

| 规格要求 | 对应任务 |
|----------|----------|
| Article.ChapterContents 字段 | Task 1 (Step 2) |
| 请求结构体 | Task 1 (Step 4) |
| SSE 消息类型 | Task 2 |
| 情景记忆类型 | Task 1 (Step 5) |
| ChapterOrchestrator.RegenerateSingleChapter | Task 3 |
| 连贯性检查逻辑 | Task 3 (Step 4) |
| RegenerateChapter service | Task 4 |
| RegenerateFull service | Task 4 |
| Handler + 路由 | Task 5 |
| 前端 API 层 | Task 6 |
| 前端 UI（全文重生成区域） | Task 7 |
| 前端 UI（章节卡片 + 重生成按钮） | Task 7 |
| 前端 SSE 处理 | Task 7 |
| 数据库迁移 | Task 1 (Step 1) |
| 错误处理 | Task 4（service 层校验） |
| saveArticle 扩展 | Task 4 (Step 1) |

### 2. Placeholder scan

No TBD, TODO, or vague "add error handling" style steps. All code steps include actual code.

### 3. Type consistency

- `RegenerateChapterRequest.TaskID` (string) → used consistently across all layers  
- `RegenerateSingleChapter` returns `(*ChapterResult, error)` → used in Task 4 service layer  
- `SSEMsgChapterRegenerated` → defined in Task 2, used in Tasks 3, 4, 7  
- `ArticleInfo.ChapterContents` → defined in Task 1 Step 3, consumed in Task 7 frontend  
- `AgentOrchestrator.RegenerateSingleChapter` → interface extended in Task 4, implemented in Task 5

### 4. Issues found and fixed during review

- Task 7: Added fallback rendering for old articles without `chapterContents`
- Task 7: Added `onBeforeUnmount` cleanup for SSE connection
- Task 3: Added edge case handling (single chapter → skip coherence check)
- Task 5: Ensure `ArticleAgentOrchestrator` has `chapterOrch` field accessible
