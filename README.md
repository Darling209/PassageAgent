# AI 爆款文章创作器 ✍️

<div align="center">

**AI 爆款文章创作器**

基于多智能体协作，自动完成从选题、大纲、正文、配图到图文合成的全流程创作

![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?style=flat-square&logo=go&logoColor=white)
![Gin](https://img.shields.io/badge/Gin-1.11-009688?style=flat-square&logo=gin&logoColor=white)
![Eino](https://img.shields.io/badge/Eino-0.9.12-FF6A00?style=flat-square&logo=go&logoColor=white)
![Vue](https://img.shields.io/badge/Vue-3.5-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-blue?style=flat-square)

</div>

## 🏗 项目简介

AI 爆款文章创作器是一个基于 **Go + Eino 框架** 构建的智能图文创作平台，通过 **5 个智能体协作** 完成从选题到图文文章的全自动创作，每个阶段都支持用户介入，实现人机协作的创作体验。

```
阶段1: 选题 → 生成 3-5 个标题方案 → 用户选择
阶段2: 标题 → 生成大纲 → 用户编辑 / AI 优化大纲
阶段3: 大纲 → 生成正文 → 分析配图需求 → 生成配图 → 图文合成
```

## 🎯 核心价值

| 特性 | 说明 | 价值 |
|------|------|------|
| 🤖 多智能体协作 | 5 个 Agent 分工协作，Eino StateGraph 编排 | 专业分工，质量更高 |
| 🎨 多元配图 | 7 种配图策略 + 自动降级 | 图文并茂，永不中断 |
| 📡 实时流式输出 | SSE 推送大纲/正文创作过程 | 所见即所得 |
| 🧠 三层记忆架构 | 情景/语义/工作记忆，个性化写作 | 越写越懂你 |
| 🖼️ 多模态输入 | 支持图片、文档、表格作参考素材 | 创作有据可依 |
| 🧑‍💻 人机协作 | 三阶段创作，每步可介入 | 创作可控 |
| 🔄 断点续传 | 任务中断后从进度恢复 | 不丢进度 |
| ⚡ 章节并行 | 多章节并行生成 + 边写边配图 | 效率提升 3 倍 |
| 💎 VIP 会员体系 | Stripe 支付 + 配额管理 | 商业化就绪 |
| 🐳 Docker 一键部署 | docker compose up 即可运行 | 5 分钟上手 |

## ✨ 功能特性

### 智能体协作

| 智能体 | 功能 | 说明 |
|--------|------|------|
| Agent 1 | 标题生成 | 根据选题生成 3-5 个标题方案供用户选择 |
| Agent 2 | 大纲生成 | 根据标题生成文章大纲（流式输出） |
| Agent 3 | 正文生成 | 根据大纲生成 Markdown 正文（流式输出，支持章节并行） |
| Agent 4 | 配图分析 | 分析正文内容，生成配图需求 |
| Agent 5 | 配图生成 | 获取图片并上传到 COS（并行处理） |
| 合成 | 合并图文 | 将配图插入正文生成完整图文 |

### 配图方式（策略模式）

系统采用策略模式实现多种配图方式，支持灵活扩展：

| 方式 | 说明 | 数据来源 | 权限 |
|------|------|---------|------|
| Pexels | 高质量图库检索 | 关键词检索 | 全部用户 |
| Mermaid | 流程图/架构图生成 | AI Prompt 生成 | 全部用户 |
| Iconify | 图标库检索 | 关键词检索 | 全部用户 |
| 表情包 | Bing 图片搜索 | 关键词检索 | 全部用户 |
| Nano Banana | DashScope AI 生图 (wanx-v1) | AI Prompt 生成 | VIP |
| SVG Diagram | AI 概念示意图 | AI Prompt 生成 | VIP |
| Picsum | 随机图片 | 降级方案 | 自动触发 |

> 当主配图方式失败时，系统会自动降级到 Picsum 随机图片，确保文章生成不中断。

### 文章风格

- 🔬 科技风格 - 专业严谨
- 💝 情感风格 - 温暖感人
- 📚 教育风格 - 通俗易懂
- 😄 轻松幽默 - 诙谐有趣

### 三层记忆架构

基于 Eino 框架原生机制实现，无侵入注入记忆上下文：

| 记忆类型 | 存储 | 说明 |
|---------|------|------|
| 情景记忆 | MySQL | 记录用户在各阶段的决策和反馈 |
| 语义记忆 | MySQL（幂等更新） | 用户长期写作画像（风格/结构/话题偏好） |
| 工作记忆 | MySQL | 当前任务对话轮次，保持短期上下文连贯性 |

> 记忆模块支持灰度上线，通过配置开关控制。

### SSE 实时通信

基于 Server-Sent Events 实现实时进度推送：

| 消息类型 | 说明 |
|---------|------|
| `AGENT1_COMPLETE` | 标题方案生成完成 |
| `AGENT2_STREAMING` | 大纲流式输出中 |
| `AGENT2_COMPLETE` | 大纲生成完成 |
| `AGENT3_STREAMING` | 正文流式输出中 |
| `AGENT3_COMPLETE` | 正文生成完成 |
| `AGENT4_COMPLETE` | 配图需求分析完成 |
| `IMAGE_COMPLETE` | 单张配图生成完成 |
| `AGENT5_COMPLETE` | 所有配图生成完成 |
| `MERGE_COMPLETE` | 图文合成完成 |
| `CHAPTER_REGENERATED` | 单章重新生成完成 |
| `ERROR` | 错误通知 |

### 多模态参考数据

支持上传多种格式文件作为 AI 创作的参考素材：

| 类型 | 格式 | 说明 |
|------|------|------|
| 图片 | PNG / JPEG / WebP / GIF | 使用 Qwen3-VL 多模态模型提取视觉信息 |
| 文档 | DOCX / MD / TXT | 自动解析文本内容 |
| 表格 | CSV / XLSX | 提取结构化数据 |

### 其他特性

- ✅ 文章管理（列表、详情、删除、导出）
- ✅ 章节级重新生成与编辑保存
- ✅ Markdown 导出
- ✅ 断点续传（任务中断后从进度恢复）
- ✅ VIP 会员体系（Stripe 支付 + 配额管理）
- ✅ 智能体执行日志追踪
- ✅ 管理后台统计分析
- ✅ ReAct 智能体（联网搜索 + 事实核查 + SEO 优化）
- ✅ 孤文恢复（自动清理过期文件）

## 🛠 技术栈

### 后端

| 技术 | 版本 | 说明 |
|------|------|------|
| Go | 1.25+ | 编程语言 |
| Gin | 1.11 | Web 框架 |
| Eino | 0.9.12 | CloudWeGo 多智能体编排框架 |
| DashScope | - | 通义千问大模型（qwen-plus / qwen3-vl-plus） |
| GORM | 1.31 | ORM 框架 |
| MySQL | 8.0 | 数据存储 |
| go-redis | 9.17 | Redis 客户端 |
| Stripe | 81.4 | 支付集成 |
| Swaggo | 1.16 | Swagger 接口文档 |
| 腾讯云 COS SDK | 0.7 | 对象存储 |
| Viper | 1.21 | 配置管理 |

### 前端

| 技术 | 版本 | 说明 |
|------|------|------|
| Vue | 3.5 | 前端框架 |
| TypeScript | 5.8 | 类型安全 |
| Ant Design Vue | 4.2 | UI 组件库 |
| Vite | 7.0 | 构建工具 |
| Pinia | 3.0 | 状态管理 |
| Vue Router | 4.5 | 路由管理 |
| ECharts | 6.0 | 数据可视化 |
| Axios | 1.11 | HTTP 客户端 |
| Marked | 17.0 | Markdown 渲染 |

## 🚀 快速开始

### 环境要求

- Go 1.25+
- Node.js 18+
- MySQL 8.0+
- Redis 7.x

### 1. 数据库初始化

```bash
mysql -uroot -p < sql/create_table.sql
mysql -uroot -p < sql/update_quota.sql
mysql -uroot -p < sql/add_phase_fields.sql
mysql -uroot -p < sql/add_article_style.sql
mysql -uroot -p < sql/add_vip_payment.sql
mysql -uroot -p < sql/add_reference_files.sql
mysql -uroot -p < sql/add_checkpoint.sql
mysql -uroot -p < sql/add_generation_stats.sql
mysql -uroot -p < sql/07_add_memory_tables.sql
mysql -uroot -p < sql/08_add_chapter_contents.sql
```

### 2. 配置后端

```bash
cd go-backend
cp config.yaml.example config.yaml
```

编辑 `config.yaml`，填写必需的 API Key：

```yaml
ai:
  dashscope:
    api_key: "your-dashscope-api-key"  # 必填：https://bailian.console.aliyun.com/

pexels:
  api_key: "your-pexels-api-key"  # 必填：https://www.pexels.com/api/
```

### 3. 启动后端

```bash
cd go-backend
go run ./cmd/server/
```

接口文档：http://localhost:8123/api/swagger/index.html

### 4. 启动前端

```bash
cd frontend
npm install
npm run dev
```

前端页面：http://localhost:5173

## 🐳 Docker 一键部署（推荐）

### 前置条件

- Docker 20.10+
- Docker Compose v2+

### 快速启动

```bash
# 1. 进入 Go 后端目录
cd go-backend

# 2. 复制环境变量配置文件
cp .env.example .env

# 3. 编辑 .env 文件，填写必需的 API Key
# 必须配置：DASHSCOPE_API_KEY 和 PEXELS_API_KEY
vim .env

# 4. 一键启动所有服务
docker compose up -d --build
```

### 服务端口

| 服务 | 端口 | 说明 |
|------|------|------|
| 前端 | 80 | 访问地址：http://localhost |
| 后端 | 8123 | API 接口：http://localhost:8123/api |
| 接口文档 | 8123 | http://localhost:8123/api/swagger/index.html |
| MySQL | 不暴露 | 仅内部网络访问 |
| Redis | 不暴露 | 仅内部网络访问 |

> **安全说明**：MySQL 和 Redis 默认不暴露端口到宿主机，仅通过 Docker 内部网络访问。如需从宿主机连接数据库进行调试，可在 `docker-compose.yml` 中取消相应 `ports` 注释。

### 常用命令

```bash
# 查看服务状态
docker compose ps

# 查看服务日志
docker compose logs -f backend    # 后端日志
docker compose logs -f frontend   # 前端日志
docker compose logs -f mysql      # 数据库日志

# 重启单个服务
docker compose restart backend

# 停止所有服务
docker compose down

# 停止并删除数据卷（清空数据）
docker compose down -v
```

### 环境变量说明

| 变量名 | 必需 | 默认值 | 说明 |
|--------|------|--------|------|
| DASHSCOPE_API_KEY | ✅ | - | 通义千问 API Key |
| PEXELS_API_KEY | ✅ | - | Pexels 图片 API Key |
| MYSQL_ROOT_PASSWORD | - | 123456 | MySQL root 密码 |
| MYSQL_DATABASE | - | ai_passage_creator | 数据库名 |
| REDIS_PASSWORD | - | redis123 | Redis 密码 |
| BACKEND_PORT | - | 8123 | 后端端口 |
| FRONTEND_PORT | - | 80 | 前端端口 |
| DASHSCOPE_IMAGE_API_KEY | - | - | AI 生图（VIP功能，留空复用 DASHSCOPE_API_KEY） |
| STRIPE_API_KEY | - | - | Stripe 支付（VIP功能） |
| TENCENT_COS_SECRET_ID | - | - | 腾讯云 COS SecretId |
| TENCENT_COS_SECRET_KEY | - | - | 腾讯云 COS SecretKey |

## 📁 项目结构

```
├── go-backend/                          # Go 后端项目
│   ├── cmd/server/main.go               # 应用入口
│   ├── internal/
│   │   ├── agent/                       # 智能体模块
│   │   │   ├── agents/                  # 各智能体实现
│   │   │   │   ├── title_generator.go
│   │   │   │   ├── outline_generator.go
│   │   │   │   ├── content_generator.go
│   │   │   │   ├── image_analyzer.go
│   │   │   │   └── content_merger.go
│   │   │   ├── parallel/                # 并行配图生成
│   │   │   │   └── image_generator.go
│   │   │   ├── tools/                   # 智能体工具（联网搜索、事实核查、SEO优化）
│   │   │   ├── context/                 # 流式处理上下文
│   │   │   ├── orchestrator.go          # 主编排器
│   │   │   ├── chapter_orchestrator.go  # 章节编排器
│   │   │   └── multimodal.go            # 多模态处理
│   │   ├── app/                         # 应用组装（依赖注入）
│   │   ├── common/                      # 常量、枚举、错误、SSE、工具函数
│   │   ├── config/                      # 配置加载（Viper）
│   │   ├── handler/                     # HTTP 处理器（Controller 层）
│   │   ├── middleware/                  # 中间件（认证、CORS、Session）
│   │   ├── memory/                      # 记忆模块中间件
│   │   ├── model/                       # 数据模型（Entity/DTO/VO）
│   │   ├── service/                     # 业务服务层
│   │   │   ├── article_agent.go         # 智能体编排服务
│   │   │   ├── article_agent_stream.go  # 流式编排服务
│   │   │   ├── image_strategy.go        # 配图策略选择器
│   │   │   ├── cos.go                   # 腾讯云 COS 上传
│   │   │   ├── pexels.go               # Pexels 图库
│   │   │   ├── dashscope_image.go       # DashScope AI 生图
│   │   │   ├── mermaid.go               # Mermaid 流程图
│   │   │   ├── iconify.go               # Iconify 图标
│   │   │   ├── emoji_pack.go            # 表情包搜索
│   │   │   ├── svg_diagram.go           # SVG 示意图
│   │   │   ├── file_parser.go           # 文件解析（多模态输入）
│   │   │   ├── checkpoint.go            # 断点续传
│   │   │   ├── memory.go                # 记忆管理
│   │   │   └── orphan_recovery.go       # 孤文恢复
│   │   └── store/                       # 数据访问层（GORM）
│   ├── docs/                            # Swagger 文档
│   ├── config.yaml                      # 配置文件
│   ├── config.yaml.example              # 配置文件示例
│   ├── docker-compose.yml               # Docker 编排
│   ├── Dockerfile                       # Go 后端 Dockerfile
│   └── go.mod
├── frontend/                            # 前端项目
│   ├── src/
│   │   ├── pages/                       # 页面组件
│   │   │   ├── article/                 # 文章相关页面
│   │   │   │   ├── ArticleCreatePage.vue    # 创作页（核心）
│   │   │   │   ├── ArticleDetailPage.vue    # 文章详情
│   │   │   │   └── ArticleListPage.vue      # 文章列表
│   │   │   ├── admin/                   # 管理后台
│   │   │   ├── user/                    # 登录注册
│   │   │   ├── HomePage.vue
│   │   │   └── VipPage.vue
│   │   ├── components/                  # 公共组件
│   │   ├── api/                         # API 接口
│   │   ├── router/                      # 路由配置
│   │   ├── stores/                      # Pinia 状态管理
│   │   ├── utils/                       # 工具函数
│   │   └── styles/                      # 全局样式
│   ├── Dockerfile                       # 前端 Dockerfile（Nginx）
│   ├── nginx.conf                       # Nginx 配置
│   └── package.json
├── sql/                                 # 数据库脚本
│   ├── create_table.sql                 # 核心建表
│   ├── init_database.sql                # 初始化数据
│   ├── add_checkpoint.sql               # 断点续传表
│   ├── add_reference_files.sql          # 多模态参考文件表
│   ├── add_generation_stats.sql         # 生成统计表
│   ├── 07_add_memory_tables.sql         # 三层记忆架构表
│   └── 08_add_chapter_contents.sql      # 章节内容快照表
└── README.md
```

## 🗄 数据库设计

### 核心表

| 表名 | 说明 |
|------|------|
| user | 用户表（含 VIP 时间、配额） |
| article | 文章表（含状态、阶段、配图方式限制） |
| chapter | 章节表（含内容、状态、配图） |
| agent_log | 智能体执行日志 |
| payment_record | 支付记录 |
| checkpoint | 断点续传检查点 |
| reference_file | 多模态参考文件 |
| agent_memory_episode | 情景记忆 |
| agent_memory_semantic | 语义记忆 |
| agent_memory_conversation | 工作记忆 |

### 文章表关键字段

```sql
taskId               -- 任务ID（UUID）
phase                -- 当前阶段：TITLE_SELECTION/OUTLINE_EDITING/CONTENT_GENERATION/COMPLETED
style                -- 文章风格
titleOptions         -- 标题方案列表（JSON）
enabledImageMethods  -- 允许的配图方式（JSON 数组）
```

## 🔑 API Key 获取

| 服务 | 获取地址 | 说明 |
|------|---------|------|
| 通义千问 | https://bailian.console.aliyun.com | 必需 |
| Pexels | https://www.pexels.com/api/ | 必需 |
| Stripe | https://dashboard.stripe.com | 支付功能 |
| 腾讯云 COS | https://console.cloud.tencent.com | 图片上传 |

## 🧪 测试账号

| 账号 | 密码 | 角色 |
|------|------|------|
| admin | 12345678 | 管理员 |
| user | 12345678 | 普通用户 |
| test | 12345678 | 测试账号 |

## 🏛 架构特点

### 多智能体编排

采用 Eino 框架的 StateGraph 实现智能体编排：

```go
graph := NewStateGraph()
graph.AddNode("title_generator", titleGeneratorAgent)
graph.AddNode("outline_generator", outlineGeneratorAgent)
graph.AddNode("content_generator", contentGeneratorAgent)
graph.AddNode("image_analyzer", imageAnalyzerAgent)
graph.AddNode("parallel_image_generator", parallelImageGenerator)
graph.AddNode("content_merger", contentMergerAgent)
graph.AddEdge(START, "title_generator")
graph.AddEdge("title_generator", "outline_generator")
graph.AddEdge("outline_generator", "content_generator")
graph.AddEdge("content_generator", "image_analyzer")
graph.AddEdge("image_analyzer", "parallel_image_generator")
graph.AddEdge("parallel_image_generator", "content_merger")
graph.AddEdge("content_merger", END)
```

### 配图策略模式

支持 7 种配图方式，通过策略模式实现灵活扩展：

```go
type ImageMethod string

const (
    ImageMethodPexels     ImageMethod = "PEXELS"
    ImageMethodNanoBanana ImageMethod = "NANO_BANANA"
    ImageMethodMermaid    ImageMethod = "MERMAID"
    ImageMethodIconify    ImageMethod = "ICONIFY"
    ImageMethodEmojiPack  ImageMethod = "EMOJI_PACK"
    ImageMethodSvgDiagram ImageMethod = "SVG_DIAGRAM"
    ImageMethodPicsum     ImageMethod = "PICSUM"
)
```

### 流式输出

基于 SSE（Server-Sent Events）实现实时进度推送：

- 大纲生成流式输出
- 正文创作流式输出
- 配图生成实时通知
- 阶段状态实时更新
- 章节重新生成通知

### 章节并行生成

正文生成阶段支持多章节并行处理，并启用「边写边配图」模式：

- 多章节并发调用 LLM 生成内容
- 每章节生成后立即触发配图分析
- 全文连贯性审核确保整体质量
- 通过配置开关灵活控制并发度

## 🔧 扩展指南

### 添加新的配图方式

1. 在 `common/image_method.go` 添加常量：

```go
const ImageMethodNewMethod ImageMethod = "NEW_METHOD"
```

2. 实现 `ImageService` 接口：

```go
type ImageService interface {
    Search(ctx context.Context, req *ImageRequest) (*ImageData, error)
    Name() string
}
```

3. 在 `image_strategy.go` 的工厂方法中注册新策略
4. 添加对应的配置项

### 添加新的文章风格

1. 在 `common/article_style.go` 添加枚举值
2. 在 `common/prompt.go` 添加对应的 Prompt 附加内容
3. 在 `article_agent.go` 的风格映射中添加处理逻辑

## 👨‍💻 作者

<a href="https://github.com/Darling209">长晴</a>
