# 文章章节重生成功能 — 设计规格

> 日期：2026-07-18
> 状态：已确认

## 1. 功能概述

文章生成完成后，用户可以：

1. **针对特定章节**补充信息并重新生成该章节（自动检查前后连贯性）
2. **针对全文**补充信息并重新生成所有章节（保留大纲，重新执行 Phase 3）
3. 补充信息纳入记忆系统（多层次：对话记忆 + 情景记忆 + 语义记忆）

---

## 2. 数据模型变更

### 2.1 Article 实体新增字段

```go
// Article 新增
ChapterContents *string `gorm:"column:chapterContents;type:json" json:"chapterContents"`
// JSON map[int]string — 各章节独立内容（section序号 → Markdown）
// 首次生成 Phase 3 完成后写入
```

数据库迁移：`ALTER TABLE article ADD COLUMN chapterContents TEXT NULL;`

### 2.2 新增请求/响应结构

```go
// RegenerateChapterRequest
type RegenerateChapterRequest struct {
    TaskID         string `json:"taskId" binding:"required"`
    SectionIndex   int    `json:"sectionIndex" binding:"required"`
    SupplementInfo string `json:"supplementInfo" binding:"required"`
}

// RegenerateFullRequest
type RegenerateFullRequest struct {
    TaskID         string `json:"taskId" binding:"required"`
    SupplementInfo string `json:"supplementInfo" binding:"required"`
}
```

### 2.3 SSE 新增消息类型

```go
SSEMsgChapterRegenerated      = "CHAPTER_REGENERATED"      // 章节重生成完成
SSEMsgFullRegenerated         = "FULL_REGENERATED"         // 全文重生成完成
SSEMsgCoherenceCheck          = "COHERENCE_CHECK"          // 连贯性检查进行中
SSEMsgChapterStreaming        = "CHAPTER_STREAMING"        // 章节流式输出（已有，重生成复用）
SSEMsgChapterContentDone      = "CHAPTER_CONTENT_DONE"     // 章节正文完成（已有）
```

### 2.4 记忆模型新增

```go
EpisodeTypeChapterRegen = "CHAPTER_REGENERATION" // 章节重生成情景
EpisodeTypeFullRegen    = "FULL_REGENERATION"    // 全文重生成情景
```

---

## 3. 后端 API 设计

### 3.1 路由

```
POST /article/regenerate-chapter  → ArticleHandler.RegenerateChapter
POST /article/regenerate-full     → ArticleHandler.RegenerateFull
```

### 3.2 Handler 层

**RegenerateChapter**：
1. 绑定 + 校验请求参数
2. 获取当前用户 → 权限校验（仅文章所有者或管理员）
3. 调用 `svc.RegenerateChapter(...)` → 异步执行
4. 返回 `{ taskId, message }`

**RegenerateFull**：结构同上，调用 `svc.RegenerateFull(...)`

### 3.3 Service 层核心流程

#### RegenerateChapter(taskID, sectionIndex, supplementInfo)

```
1. 校验：文章状态 == COMPLETED，章节序号有效
2. 记录用户对话轮次 (role=user, content=supplementInfo)
3. 从 DB 加载完整文章 → 重建 ArticleState
4. 调用 ChapterOrchestrator.RegenerateSingleChapter(state, sectionIndex, supplementInfo):
   a. 构建增强 prompt（大纲要点 + 补充信息 + 前后章节上下文）
   b. 调用 processChapter 逻辑生成新内容
   c. 连贯性检查：LLM 比较过渡 → 必要时微调
5. 更新 state.ChapterContents[sectionIndex] → 重新合并 FullContent
6. 持久化 FullContent + ChapterContents 到 DB
7. 记录 AI 响应对话轮次
8. 归档情景记忆 (EpisodeTypeChapterRegen)
9. 触发语义记忆更新（若补充信息含偏好表达）
10. SSE 推送 CHAPTER_REGENERATED
```

#### RegenerateFull(taskID, supplementInfo)

```
1. 校验：文章状态 == COMPLETED
2. 记录用户对话轮次
3. 从 DB 加载文章 → 重建 ArticleState
4. 设置 state 的补充信息字段（用于注入每章节 prompt）
5. 清理章节级检查点 → 重新执行 ExecutePhase3Async
   （编排器内部自动按检查点跳过已完成章节 → 清理后全量重生成）
6. 归档情景记忆 (EpisodeTypeFullRegen)
7. 触发语义记忆更新
8. SSE 推送 FULL_REGENERATED
```

### 3.4 ChapterOrchestrator 新增方法

```go
RegenerateSingleChapter(ctx, state, sectionIndex, supplementInfo) (*ChapterResult, error)
checkCoherence(ctx, state, sectionIndex, newContent) (needAdjust bool, adjustedContent string)
microAdjustTransitions(ctx, prevContent, newContent, nextContent) (string, error)
```

**连贯性检查逻辑**：
1. 提取前章节末尾 200 字 + 后章节开头 200 字
2. 边界情况：首个章节仅检查与后章节的过渡；末章节仅检查与前章节的过渡；
   仅 1 个章节的文章跳过连贯性检查
3. LLM 单次调用（temperature=0.3），检查过渡是否自然
4. 若不连贯 → 调用 microAdjustTransitions 微调过渡句（仅修改过渡段，不动主体内容）

**首次生成保存 ChapterContents**：
- `saveArticle` 方法扩展：将 `state.ChapterResults` 序列化为 JSON map 写入 `ChapterContents` 字段

**SSE 重连机制**：
- 首次生成完成后 SSE 通道已关闭（`sseManager.Complete`）
- 重生成触发时，前端重新连接 `GET /article/progress/{taskId}`（SSE）
- 后端在 `RegenerateChapter`/`RegenerateFull` 启动前通过 `sseManager.Register(taskID)` 注册新通道

---

## 4. 前端设计

### 4.1 ArticleDetailPage.vue 改动

**全文重生成区域**（标题与大纲之间）：
- 折叠式补充信息栏
- 按钮：`<EditOutlined /> 补充信息，重新生成全文`
- 展开后：textarea（placeholder="请补充你希望融入全文的信息…"）+ 确认按钮 + 取消按钮
- 重生成中：全局 loading 遮罩 + SSE 进度

**章节卡片改造**：
- 当前整段渲染改为按 outline.sections 分段渲染
- 每段从 `article.chapterContents[section]` 取内容
- 每段右下角：`<EditOutlined />` 图标按钮
- 点击展开：textarea + "重新生成本章"按钮
- 重生成中：该章节区域骨架屏/loading

**SSE 事件处理**：
- 监听新事件类型，实时更新 UI
- `CHAPTER_STREAMING`：流式更新目标章节内容
- `CHAPTER_REGENERATED`：章节重生成完成，替换内容
- `FULL_REGENERATED`：全文重生成完成，刷新页面
- `COHERENCE_CHECK`：显示"正在检查连贯性…"

### 4.2 新增 API 调用

```ts
export async function regenerateChapter(body: API.RegenerateChapterRequest)
export async function regenerateFull(body: API.RegenerateFullRequest)
```

---

## 5. 记忆集成设计

| 时机 | 记忆类型 | 内容 |
|------|----------|------|
| 用户提交补充信息 | Conversation | role=user, content=原文 |
| 重生成完成后 | Conversation | role=assistant, content=结果摘要(前200字) |
| 重生成完成后 | Episodic | EpisodeType: REGENERATION, Summary: 补充摘要, KeyDecisions: 触发原因+修改范围, Importance: 0.7 |
| 补充含偏好表达 | Semantic | 更新写作画像(如"更口语化"→style偏好) |

---

## 6. 错误处理

| 场景 | 处理 |
|------|------|
| 文章状态非 COMPLETED | `ErrParams: "仅已完成文章支持重生成"` |
| 章节序号不存在 | `ErrParams: "指定章节不存在"` |
| 重生成超时/LLM失败 | 回退到原始内容，SSE 推送错误 |
| 并发重生成 | 检查状态锁，同一文章同时仅允许一个重生成任务 |
| 非所有者操作 | `ErrNoAuth` |

---

## 7. 涉及文件清单

### 后端
| 文件 | 改动 |
|------|------|
| `internal/model/article.go` | Article 新增 ChapterContents 字段 |
| `internal/model/article_request.go` | 新增 RegenerateChapterRequest / RegenerateFullRequest |
| `internal/model/memory.go` | 新增 EpisodeType 常量 |
| `internal/common/sse.go` | 新增 SSE 消息类型常量 |
| `internal/handler/article.go` | 新增 RegenerateChapter / RegenerateFull handler |
| `internal/service/article.go` | 新增 RegenerateChapter / RegenerateFull 方法 + saveArticle 扩展保存 ChapterContents |
| `internal/agent/chapter_orchestrator.go` | 新增 RegenerateSingleChapter / checkCoherence / microAdjustTransitions |
| `internal/app/app.go` | 注册新路由 |
| `sql/` | 新增迁移 SQL |

### 前端
| 文件 | 改动 |
|------|------|
| `frontend/src/api/articleController.ts` | 新增 regenerateChapter / regenerateFull API |
| `frontend/src/api/typings.d.ts` | 新增请求/响应类型定义 |
| `frontend/src/pages/article/ArticleDetailPage.vue` | 全文重生成区域 + 章节卡片改造 + 补充信息输入 + SSE 处理 |
| `frontend/src/pages/article/components/ChapterCard.vue` | 可能新增独立章节卡片组件 |
