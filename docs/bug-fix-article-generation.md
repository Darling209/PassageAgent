# 文章生成 Bug 修复记录

> 修复日期：2026-07-07

---

## Bug 1：配图方式说明泄露到文章正文

### 现象

生成的文章正文中出现了以下不该出现的内容：

```
【重要】可用的配图方式（请严格只从以下方式中选择，禁止使用未列出的方式）：
PEXELS: Pexels 图库
NANO_BANANA: DashScope AI 生图
MERMAID: Mermaid 流程图生成
...
各配图方式的使用要求：
- PEXELS: 提供英文搜索关键词(keywords)，要准确、具体。prompt 留空。
...
```

### 根因

`Agent4ImageRequirementsPrompt`（`prompt.go:96`）提示词存在设计缺陷：

1. **元指令与文章内容混在同一消息中**：配图方式的说明（可用配图方式 + 各配图方式使用要求）和文章正文混在同一个 `UserMessage` 中发送给 LLM
2. **LLM 无法区分"给模型的指令"和"要处理的文章内容"**：因此在返回 `contentWithPlaceholders` 时，会将这些指令性文字也一并写入文章正文
3. **`【重要】` 格式的指令头与文章标注风格相似**：进一步增加了 LLM 混淆的概率

### 解决方案

**方案核心：System / User 消息分离**

将原来的单一 Prompt 拆分为两个独立常量，利用 LLM 的 System/User 角色区分能力：

#### 1. 拆分提示词（`prompt.go`）

| 旧设计 | 新设计 |
|--------|--------|
| `Agent4ImageRequirementsPrompt`（单一 UserMessage） | `Agent4ImageRequirementsSystemPrompt`（System 消息，包含角色、配图方式、规则、JSON 格式） |
| — | `Agent4ImageRequirementsUserPrompt`（User 消息，仅包含文章内容） |

新 SystemPrompt 新增【关键约束】段落，明确禁止 5 类内容出现在 `contentWithPlaceholders`：

- 禁止将"可用的配图方式"列表写进正文
- 禁止将"各配图方式的使用要求"写进正文
- 禁止在正文中添加配图说明、图片来源标注
- 禁止修改或重写原文内容
- 禁止保留原文中的方法名

#### 2. 调用层改造（3 个文件）

将原来的单一 UserMessage 改为 System + User 双消息：

```go
// 改造前
msg, err := o.chatModel.Generate(ctx, []*schema.Message{
    schema.UserMessage(prompt),
})

// 改造后
msg, err := o.chatModel.Generate(ctx, []*schema.Message{
    schema.SystemMessage(systemPrompt),  // 元指令
    schema.UserMessage(userPrompt),      // 文章内容
})
```

涉及文件：
- `internal/agent/chapter_orchestrator.go` — `analyzeSectionImages()`
- `internal/agent/agents/image_analyzer.go` — `Execute()`
- `internal/service/article_agent.go` — `agent4AnalyzeImageRequirements()`

---

## Bug 2：SVG 概念示意图无法正常显示

### 现象

生成的 SVG 示意图上传到 COS 后无法在浏览器中渲染显示。

### 根因

两条路径共同导致问题：

**路径 A：LLM 输出含代码块包裹**

LLM（DashScope/Qwen）几乎总是用 markdown 代码块包裹生成的 SVG 代码：

````
```svg
<svg xmlns="..." viewBox="0 0 800 600">...</svg>
```
````

**路径 B：验证逻辑过于宽松**

原来的 `isValidSVG()` 只检查内容中是否**包含** `<svg` 和 `</svg>` 子串——代码块内的 SVG 片段能通过验证，但整个文件包含了 markdown 代码围栏，浏览器无法识别为有效 SVG。

### 解决方案

**方案核心：代码提取 + 严格验证 + 源头提示**

#### 1. 新增 `extractPureSVG()` 函数（`svg_diagram.go`）

从 LLM 响应中逐层剥离包裹，提取纯 SVG 代码：

| 步骤 | 处理内容 | 示例 |
|------|---------|------|
| 第一步 | 剥离最外层 markdown 代码块 | ```` ```svg\n...\n``` ```` → 内部内容 |
| 第二步 | 从 HTML 壳中提取 SVG 核心 | 定位 `<svg ...>` 到 `</svg>` 的精确区间 |
| 第三步 | 再次剥离可能残留的代码块标记 | 防御性二次清理 |

#### 2. 增强 `isValidSVG()` 验证

从宽松的"包含"检查升级为严格的前缀检查：

| 检查项 | 改造前 | 改造后 |
|--------|--------|--------|
| 开头验证 | 无 | 必须以 `<svg` 或 `<?xml` 开头 |
| 完整性 | 包含 `<svg` + `</svg>` | 保留 |
| 防污染 | 无 | 禁止包含 ` ``` ` markdown 标记 |
| 日志 | 无 | 验证失败时输出具体原因和内容前缀 |

#### 3. 优化提示词（`prompt.go`）

在 `SVGDiagramGenerationPrompt` 输出要求中追加：

```
切勿用 markdown 代码块包裹输出（不要使用三个反引号），仅输出纯 SVG 代码。
```

从源头降低 LLM 包裹代码块的概率。

---

## 修改文件清单

| 文件 | Bug 1 | Bug 2 |
|------|:-----:|:-----:|
| `internal/common/prompt.go` | ✅ 拆分 Prompt | ✅ 优化 SVG 提示词 |
| `internal/agent/chapter_orchestrator.go` | ✅ System/User 分离 | — |
| `internal/agent/agents/image_analyzer.go` | ✅ System/User 分离 | — |
| `internal/service/article_agent.go` | ✅ System/User 分离 | — |
| `internal/service/svg_diagram.go` | — | ✅ extractPureSVG + isValidSVG |

---

## 设计原则总结

1. **System/User 消息分离**：凡是需要给 LLM 传递"规则/元指令"和"待处理内容"的场景，必须用 System 消息承载元指令、User 消息承载内容，避免混淆
2. **输出验证不信任 LLM**：LLM 的输出不可靠（会包裹代码块、添加额外文本），必须在入库前做严格的格式提取和校验
3. **防御性编程**：每一步清理后都应假设仍有残留，多做一轮检查
