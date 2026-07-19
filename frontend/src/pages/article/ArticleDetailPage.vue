<template>
  <div class="article-detail-page">
    <div class="page-header">
      <div class="header-container">
        <div class="header-actions">
          <a-button @click="goBack" class="back-btn">
            <template #icon>
              <ArrowLeftOutlined />
            </template>
            返回
          </a-button>
          <div class="right-actions">
            <a-button
              v-if="article?.status === 'FAILED'"
              type="primary"
              danger
              @click="handleRetry"
              class="retry-btn"
            >
              <template #icon>
                <RedoOutlined />
              </template>
              重新创建
            </a-button>
            <a-button type="primary" @click="exportMarkdown" class="export-btn">
              <template #icon>
                <DownloadOutlined />
              </template>
              导出 Markdown
            </a-button>
          </div>
        </div>
      </div>
    </div>

    <div class="container">
      <a-spin :spinning="loading" tip="加载中...">
        <a-card :bordered="false" v-if="article" class="article-card">
          <!-- 标题 -->
          <div class="title-section">
            <h1 class="main-title">{{ article.mainTitle }}</h1>
            <p class="sub-title">{{ article.subTitle }}</p>
            <div class="meta-info">
              <a-tag :color="getStatusColor(article.status ?? '')" class="status-tag">
                {{ getStatusText(article.status ?? '') }}
              </a-tag>
              <span class="time">创建于 {{ article.createTime ? formatDate(article.createTime) : '' }}</span>
            </div>
          </div>

          <!-- 参考文件列表 -->
          <div v-if="taskFiles.length > 0" class="reference-files-section">
            <div class="ref-files-header" @click="showReferenceFiles = !showReferenceFiles">
              <h2 class="section-title">
                <PaperClipOutlined class="section-icon" />
                参考素材
                <a-tag class="file-count-tag">{{ taskFiles.length }} 个文件</a-tag>
              </h2>
              <span :class="['toggle-arrow', { expanded: showReferenceFiles }]">▼</span>
            </div>
            <Transition name="expand">
              <div v-show="showReferenceFiles" class="ref-files-list">
                <div
                  v-for="file in taskFiles"
                  :key="file.fileId"
                  class="ref-file-item"
                >
                  <div class="ref-file-icon">
                    <component :is="getFileTypeIcon(file.fileType || '')" />
                  </div>
                  <div class="ref-file-info">
                    <div class="ref-file-name">{{ file.fileName }}</div>
                    <div class="ref-file-meta">
                      <a-tag :color="getFileTypeColor(file.fileType || '')" size="small">
                        {{ getFileTypeLabel(file.fileType || '') }}
                      </a-tag>
                      <span class="ref-file-size">{{ formatFileSize(file.fileSize || 0) }}</span>
                    </div>
                  </div>
                </div>
              </div>
            </Transition>
          </div>

          <a-divider v-if="taskFiles.length > 0" />

          <!-- 执行日志面板 -->
          <div v-if="executionStats && executionStats.logs && executionStats.logs.length > 0" class="execution-logs-section">
            <div class="logs-header" @click="showExecutionLogs = !showExecutionLogs">
              <h2 class="section-title">
                <ClockCircleOutlined class="section-icon" />
                执行日志
                <a-tag :color="getStatusColor(executionStats.overallStatus ?? '')" class="status-tag-small">
                  {{ executionStats.overallStatus ?? '' }}
                </a-tag>
              </h2>
              <ThunderboltOutlined :class="['toggle-icon', { expanded: showExecutionLogs }]" />
            </div>

            <Transition name="expand">
              <div v-show="showExecutionLogs" class="logs-content">
                <!-- 统计概览 -->
                <div class="stats-summary">
                  <div class="stat-item">
                    <span class="label">总耗时</span>
                    <span class="value">{{ executionStats.totalDurationMs ?? 0 }}ms</span>
                  </div>
                  <div class="stat-item">
                    <span class="label">智能体数量</span>
                    <span class="value">{{ executionStats.agentCount ?? 0 }}</span>
                  </div>
                  <div class="stat-item">
                    <span class="label">平均耗时</span>
                    <span class="value">
                      {{ executionStats.agentCount && executionStats.totalDurationMs ? Math.round(executionStats.totalDurationMs / executionStats.agentCount) : 0 }}ms
                    </span>
                  </div>
                </div>

                <!-- 智能体时间线 -->
                <div class="agent-timeline">
                  <div
                    v-for="log in executionStats.logs"
                    :key="log.id"
                    :class="['timeline-item', log.status?.toLowerCase()]"
                  >
                    <div class="timeline-indicator">
                      <CheckCircleOutlined v-if="log.status === 'SUCCESS'" class="icon success" />
                      <CloseCircleOutlined v-else-if="log.status === 'FAILED'" class="icon failed" />
                      <LoadingOutlined v-else class="icon running" />
                    </div>
                    <div class="timeline-content">
                      <div class="timeline-header">
                        <span class="agent-name">{{ getAgentDisplayName(log.agentName ?? '') }}</span>
                        <span class="duration">{{ log.durationMs ?? 0 }}ms</span>
                      </div>
                      <div class="timeline-time">
                        {{ log.startTime ? formatDate(log.startTime) : '' }}
                      </div>
                      <div v-if="log.errorMessage" class="error-message">
                        <CloseCircleOutlined /> {{ log.errorMessage }}
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            </Transition>
          </div>

          <a-divider v-if="executionStats && executionStats.logs && executionStats.logs.length > 0" />

          <!-- 大纲 -->
          <div v-if="article.outline && article.outline.length > 0" class="outline-section">
            <h2 class="section-title">
              <OrderedListOutlined class="section-icon" />
              文章大纲
            </h2>
            <div class="outline-list">
              <div v-for="item in article.outline" :key="item.section" class="outline-item">
                <div class="outline-title">{{ item.section }}. {{ item.title }}</div>
                <ul class="outline-points">
                  <li v-for="(point, idx) in item.points" :key="idx">{{ point }}</li>
                </ul>
              </div>
            </div>
          </div>

          <a-divider v-if="article.outline && article.outline.length > 0" />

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

          <!-- 文章正文（按章节分段） -->
          <div v-if="article?.status === 'COMPLETED' && computedChapterContents" class="content-section">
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
              <div v-if="!showComparison.has(item.section)" class="chapter-content markdown-content" v-html="markdownToHtml(computedChapterContents?.[item.section] || '')"></div>

              <!-- 新旧对比视图 -->
              <Transition name="expand">
                <div v-if="showComparison.has(item.section)" class="comparison-view">
                  <div class="comparison-grid">
                    <div class="old-panel">
                      <h4 class="panel-title old-title">旧版本</h4>
                      <div class="panel-content markdown-content" v-html="markdownToHtml(chapterSnapshots[item.section] || '')"></div>
                    </div>
                    <div class="new-panel">
                      <h4 class="panel-title new-title">新版本（预览）</h4>
                      <div class="panel-content markdown-content" v-html="markdownToHtml(chapterPreviews[item.section] || '')"></div>
                    </div>
                  </div>
                  <div class="comparison-actions">
                    <a-button type="primary" @click="handleSaveChapter(item.section)">
                      <template #icon><CheckOutlined /></template>
                      保存新版本
                    </a-button>
                    <a-button @click="handleCancelChapter(item.section)">
                      <template #icon><CloseOutlined /></template>
                      取消
                    </a-button>
                  </div>
                </div>
              </Transition>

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
          <div v-else-if="article?.status === 'COMPLETED' && !computedChapterContents" class="content-section">
            <h2 class="section-title">
              <FileTextOutlined class="section-icon" />
              文章正文
            </h2>
            <div v-if="article.fullContent" class="markdown-content" v-html="markdownToHtml(article.fullContent)"></div>
            <div v-else-if="article.content" class="markdown-content" v-html="markdownToHtml(article.content)"></div>
          </div>

          <!-- 配图（仅在没有 fullContent 和 chapterContents 时单独展示） -->
          <div v-if="!article?.fullContent && !article?.chapterContents && article?.images && article.images.length > 0" class="images-section">
            <h2 class="section-title">
              <PictureOutlined class="section-icon" />
              文章配图
            </h2>
            <div class="images-grid">
              <div v-for="image in article.images" :key="image.position" class="image-item">
                <img :src="image.url" :alt="image.description" />
                <div class="image-info">
                  <span class="badge">{{ image.method }}</span>
                  <span class="keywords">{{ image.keywords }}</span>
                </div>
              </div>
            </div>
          </div>
        </a-card>
      </a-spin>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { message, Modal } from 'ant-design-vue'
import {
  ArrowLeftOutlined,
  DownloadOutlined,
  OrderedListOutlined,
  FileTextOutlined,
  PictureOutlined,
  ClockCircleOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  LoadingOutlined,
  RedoOutlined,
  ThunderboltOutlined,
  PaperClipOutlined,
  FileImageOutlined,
  FileExcelOutlined,
  EditOutlined,
  CheckOutlined,
  CloseOutlined,
  ReloadOutlined
} from '@ant-design/icons-vue'
import { getArticle, getExecutionLogs, getTaskFiles, regenerateChapter, regenerateFull, saveChapterContent } from '@/api/articleController'
import { marked } from 'marked'
import dayjs from 'dayjs'
import { connectSSE, closeSSE, type SSEMessage } from '@/utils/sse'

const router = useRouter()
const route = useRoute()

const loading = ref(false)
const article = ref<API.ArticleVO | null>(null)
const executionStats = ref<API.AgentExecutionStats | null>(null)
const logsLoading = ref(false)
const showExecutionLogs = ref(false)
const taskFiles = ref<API.ReferenceFile[]>([])
const showReferenceFiles = ref(true)

// 重生成相关
const showFullRegenInput = ref(false)
const fullRegenSupplement = ref('')
const regeneratingFull = ref(false)

// 章节级重生成状态
const expandingChapterIndex = ref<number | null>(null)
const chapterSupplements = ref<Record<number, string>>({})
const regeneratingChapters = ref<Set<number>>(new Set())

// 预览对比状态
const chapterPreviews = ref<Record<number, string>>({})
const chapterSnapshots = ref<Record<number, string>>({})  // 旧版本快照（发起重生成时锁定）
const showComparison = ref<Set<number>>(new Set())

// SSE
let regenEventSource: EventSource | null = null

// 计算章节内容：优先使用 chapterContents，否则从 fullContent 解析
const computedChapterContents = computed(() => {
  if (!article.value) return null
  // 优先使用新版 chapterContents 字段
  if (article.value.chapterContents && Object.keys(article.value.chapterContents).length > 0) {
    return article.value.chapterContents
  }
  // 旧文章：从 fullContent 解析出各章节内容
  const fullContent = article.value.fullContent || article.value.content || ''
  const outline = article.value.outline || []
  if (!fullContent || outline.length === 0) return null

  const result: Record<number, string> = {}
  // 按 outline 中每个章节的标题在 fullContent 中定位并切割
  for (let i = 0; i < outline.length; i++) {
    const sec = outline[i]
    const nextSec = outline[i + 1]
    // 用章节标题（## 开头）定位
    const titlePattern = `## ${sec.title.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`
    const startMatch = fullContent.match(new RegExp(titlePattern))
    if (!startMatch || startMatch.index === undefined) continue

    const startIdx = startMatch.index
    let endIdx: number
    if (nextSec) {
      const nextPattern = `## ${nextSec.title.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`
      const nextMatch = fullContent.match(new RegExp(nextPattern))
      endIdx = nextMatch && nextMatch.index !== undefined ? nextMatch.index : fullContent.length
    } else {
      endIdx = fullContent.length
    }
    result[sec.section] = fullContent.slice(startIdx, endIdx).trim()
  }
  return Object.keys(result).length > 0 ? result : null
})

// 清理 LLM 生成的元文本（旧文章兼容）
const CLEAN_META_PATTERNS = [
  /^(好的|让我|我先|首先|现在).{0,30}(来写|开始|展开|撰写|生成)/,
  /^主标题[：:].*/,
  /^正文[：:]\s*$/,
  /^非正文.*/,
  /^按照推荐工作流程.*/,
]

const cleanContent = (raw: string): string => {
  if (!raw) return ''
  let content = raw
  // 去除工具调用 JSON
  content = content.replace(/\s*\{[^{}]*"type"\s*:\s*"function"[^{}]*"name"\s*:\s*"(web_search|fact_check|seo_optimize)"[^{}]*\}/g, '')
  // 截取从第一个 ## 标题开始
  const h2Idx = content.indexOf('\n## ')
  if (h2Idx >= 0) {
    content = content.slice(h2Idx + 1)
  } else if (content.indexOf('## ') === 0) {
    // already starts with heading
  } else {
    const anyIdx = content.indexOf('## ')
    if (anyIdx > 0) content = content.slice(anyIdx)
  }
  // 按行去除元文本
  content = content.split('\n').filter(line => {
    const trimmed = line.trim()
    if (!trimmed) return true // keep empty lines
    return !CLEAN_META_PATTERNS.some(p => p.test(trimmed))
  }).join('\n')
  return content.trim()
}

// Markdown 转 HTML
const markdownToHtml = (markdown: string) => {
  return marked(cleanContent(markdown))
}

// 加载文章
const loadArticle = async () => {
  const taskId = route.params.taskId as string
  if (!taskId) {
    message.error('文章ID不存在')
    return
  }

  loading.value = true
  try {
    const res = await getArticle({ taskId })
    article.value = res.data.data || null
    // 自动加载执行日志和参考文件
    await Promise.all([
      loadExecutionLogs(taskId),
      loadTaskFiles(taskId),
    ])
  } catch (error) {
    message.error((error as Error).message || '加载失败')
  } finally {
    loading.value = false
  }
}

// 加载任务关联的参考文件
const loadTaskFiles = async (taskId: string) => {
  try {
    const res = await getTaskFiles({ taskId })
    const data = res.data.data
    if (data?.files) {
      taskFiles.value = data.files
    }
  } catch (error) {
    console.error('加载参考文件失败:', error)
  }
}

// 加载执行日志
const loadExecutionLogs = async (taskId: string) => {
  logsLoading.value = true
  try {
    const res = await getExecutionLogs({ taskId })
    executionStats.value = res.data.data || null
  } catch (error) {
    console.error('加载执行日志失败:', error)
  } finally {
    logsLoading.value = false
  }
}

// 返回
const goBack = () => {
  router.back()
}

// 导出 Markdown
const exportMarkdown = () => {
  if (!article.value) return

  let markdown = `# ${article.value.mainTitle}\n\n`
  markdown += `> ${article.value.subTitle}\n\n`

  // 优先使用完整图文
  if (article.value.fullContent) {
    markdown += article.value.fullContent
  } else {
    if (article.value.outline && article.value.outline.length > 0) {
      markdown += `## 目录\n\n`
      article.value.outline.forEach(item => {
        markdown += `${item.section}. ${item.title}\n`
      })
      markdown += `\n---\n\n`
    }

    markdown += article.value.content || ''

    if (article.value.images && article.value.images.length > 0) {
      markdown += `\n\n## 配图\n\n`
      article.value.images.forEach(image => {
        markdown += `![${image.description}](${image.url})\n\n`
      })
    }
  }

  const blob = new Blob([markdown], { type: 'text/markdown' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${article.value.mainTitle}.md`
  a.click()
  URL.revokeObjectURL(url)

  message.success('导出成功')
}

// 格式化日期
const formatDate = (date: string) => {
  return dayjs(date).format('YYYY-MM-DD HH:mm:ss')
}

// 获取状态颜色
const getStatusColor = (status: string) => {
  const colorMap: Record<string, string> = {
    PENDING: 'default',
    PROCESSING: 'processing',
    COMPLETED: 'success',
    FAILED: 'error',
  }
  return colorMap[status] || 'default'
}

// 获取状态文本
const getStatusText = (status: string) => {
  const textMap: Record<string, string> = {
    PENDING: '等待中',
    PROCESSING: '生成中',
    COMPLETED: '已完成',
    FAILED: '失败',
  }
  return textMap[status] || status
}

// 获取智能体显示名称
const getAgentDisplayName = (agentName: string) => {
  const nameMap: Record<string, string> = {
    'agent1_generate_titles': '生成标题',
    'agent2_generate_outline': '生成大纲',
    'agent3_generate_content': '生成正文',
    'agent4_analyze_image_requirements': '分析配图需求',
    'agent5_generate_images': '生成配图',
    'agent6_merge_content': '图文合成',
    'ai_modify_outline': 'AI修改大纲'
  }
  return nameMap[agentName] || agentName
}

// 获取文件类型图标
const getFileTypeIcon = (fileType: string) => {
  switch (fileType) {
    case 'IMAGE': return FileImageOutlined
    case 'TABLE': return FileExcelOutlined
    default: return FileTextOutlined
  }
}

// 获取文件类型标签颜色
const getFileTypeColor = (fileType: string) => {
  switch (fileType) {
    case 'IMAGE': return 'blue'
    case 'DOCUMENT': return 'green'
    case 'TABLE': return 'orange'
    default: return 'default'
  }
}

// 获取文件类型中文名
const getFileTypeLabel = (fileType: string) => {
  const map: Record<string, string> = {
    'IMAGE': '图片',
    'DOCUMENT': '文档',
    'TABLE': '表格',
  }
  return map[fileType] || fileType
}

// 格式化文件大小
const formatFileSize = (bytes: number) => {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

// 重试（重新创建文章）
const handleRetry = () => {
  if (!article.value) return

  Modal.confirm({
    title: '确认重试',
    content: '将使用相同的选题和配置重新创建文章，是否继续？',
    okText: '确认',
    cancelText: '取消',
    onOk: () => {
      router.push({
        path: '/create',
        query: {
          topic: article.value?.topic
        }
      })
    }
  })
}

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

  // 快照旧版本内容（在调用 API 之前锁定）
  const oldContent = computedChapterContents.value?.[sectionIndex] || ''
  chapterSnapshots.value = { ...chapterSnapshots.value, [sectionIndex]: oldContent }
  // 清空该章节的预览缓存（如果之前有）
  if (chapterPreviews.value[sectionIndex]) {
    delete chapterPreviews.value[sectionIndex]
    chapterPreviews.value = { ...chapterPreviews.value }
  }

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

// 保存预览的章节内容
const handleSaveChapter = async (section: number) => {
  const newContent = chapterPreviews.value[section]
  if (!article.value) return
  if (!newContent) {
    message.error('预览内容为空，无法保存')
    return
  }
  try {
    await saveChapterContent({
      taskId: article.value.taskId!,
      sectionIndex: section,
      content: newContent
    })
    // 更新本地 article 数据
    if (article.value.chapterContents) {
      article.value.chapterContents = {
        ...article.value.chapterContents,
        [section]: newContent
      }
    }
    delete chapterPreviews.value[section]
    chapterPreviews.value = { ...chapterPreviews.value }
    delete chapterSnapshots.value[section]
    chapterSnapshots.value = { ...chapterSnapshots.value }
    const set = new Set(showComparison.value)
    set.delete(section)
    showComparison.value = set
    message.success('章节已保存')
  } catch (error) {
    message.error((error as Error).message || '保存失败')
  }
}

// 取消保存预览的章节内容
const handleCancelChapter = (section: number) => {
  delete chapterPreviews.value[section]
  chapterPreviews.value = { ...chapterPreviews.value }
  delete chapterSnapshots.value[section]
  chapterSnapshots.value = { ...chapterSnapshots.value }
  const set = new Set(showComparison.value)
  set.delete(section)
  showComparison.value = set
}

// SSE 处理重生成进度
const connectRegenSSE = () => {
  if (!article.value) return
  closeSSE(regenEventSource)

  regenEventSource = connectSSE(article.value.taskId!, {
    onMessage: (msg: SSEMessage) => {
      switch (msg.type) {
        case 'CHAPTER_STREAMING':
          // 流式更新到预览区域
          if (!chapterPreviews.value[msg.section]) {
            chapterPreviews.value[msg.section] = ''
          }
          chapterPreviews.value[msg.section] += msg.content
          break
        case 'CHAPTER_REGENERATED':
          if (msg.isPreview) {
            // 预览模式：存储到预览区，不自动保存
            chapterPreviews.value = { ...chapterPreviews.value, [msg.section]: msg.content || '' }
            const set = new Set(showComparison.value)
            set.add(msg.section)
            showComparison.value = set
            const s = new Set(regeneratingChapters.value)
            s.delete(msg.section)
            regeneratingChapters.value = s
          } else {
            // 非预览模式：直接更新（兼容旧版）
            updateChapterContent(msg.section, () => msg.content || '')
          }
          break
        case 'FULL_REGENERATED':
          regeneratingFull.value = false
          message.success('全文重生成完成')
          loadArticle()
          break
        case 'ALL_COMPLETE':
          // ALL_COMPLETE 在后端全文重生成完成时发送，等效于 FULL_REGENERATED
          if (regeneratingFull.value) {
            regeneratingFull.value = false
            message.success('全文重生成完成')
            loadArticle()
          }
          break
        case 'COHERENCE_CHECK':
          message.info('正在检查章节连贯性...')
          break
        case 'REGENERATION_ERROR':
          message.error(msg.message || '重生成失败')
          // 只有全文中再生错误才清除
          if (msg.section == null) {
            regeneratingFull.value = false
          }
          // 仅清除出错的章节（如果 section 存在）
          if (msg.section != null) {
            const s = new Set(regeneratingChapters.value)
            s.delete(msg.section)
            regeneratingChapters.value = s
          }
          break
      }
    },
    onError: () => {
      // 连接级错误（如网络断开）不清除章节状态，服务端可能仍在处理
      regeneratingFull.value = false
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
  // 直接更新响应式数据，由 Vue 的 v-html="markdownToHtml(...)" 自动重渲染
  if (!article.value) return
  if (!article.value.chapterContents) {
    article.value.chapterContents = {} as Record<number, string>
  }
  const prev = article.value.chapterContents[section] || ''
  article.value.chapterContents[section] = updater(prev)
}

// 取消重生成输入
const cancelFullRegen = () => {
  showFullRegenInput.value = false
  fullRegenSupplement.value = ''
}

onMounted(() => { loadArticle() })

// 组件卸载前关闭 SSE
onBeforeUnmount(() => {
  closeSSE(regenEventSource)
})
</script>

<style scoped lang="scss">
.article-detail-page {
  background: var(--color-background-secondary);
  min-height: 100vh;
  padding-bottom: 60px;

  .page-header {
    background: var(--gradient-hero);
    padding: 20px;
    margin-bottom: 24px;
  }

  .header-container {
    max-width: 1200px;
    margin: 0 auto;
  }

  .header-actions {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .right-actions {
    display: flex;
    gap: 12px;
  }

  .back-btn {
    background: white;
    border: 1px solid var(--color-border);
    color: var(--color-text);
    font-size: 13px;
    transition: all var(--transition-fast);
    border-radius: var(--radius-md);

    &:hover {
      background: var(--color-background-secondary);
      border-color: var(--color-border);
      color: var(--color-text);
    }
  }

  .retry-btn {
    background: #ff4d4f;
    color: white;
    border: none;
    font-weight: 600;
    font-size: 13px;
    transition: all var(--transition-fast);
    border-radius: var(--radius-md);

    &:hover {
      opacity: 0.9;
      transform: translateY(-1px);
    }
  }

  .export-btn {
    background: var(--gradient-primary);
    color: white;
    border: none;
    font-weight: 600;
    font-size: 13px;
    transition: all var(--transition-fast);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-green);

    &:hover {
      opacity: 0.9;
      transform: translateY(-1px);
    }
  }

  .container {
    max-width: 1200px;
    margin: 0 auto;
    padding: 0 20px;
  }

  .article-card {
    border-radius: var(--radius-xl);
    border: 1px solid var(--color-border);
    box-shadow: var(--shadow-md);
    background: white;

    :deep(.ant-card-body) {
      padding: 40px;
    }
  }

  .title-section {
    margin-bottom: 28px;
    text-align: center;

    .main-title {
      font-size: 28px;
      font-weight: 700;
      margin: 0 0 10px;
      color: var(--color-text);
      line-height: 1.3;
      letter-spacing: -0.5px;
    }

    .sub-title {
      font-size: 16px;
      color: var(--color-text-secondary);
      margin: 0 0 20px;
    }

    .meta-info {
      display: flex;
      align-items: center;
      justify-content: center;
      gap: 12px;
      color: var(--color-text-muted);
      font-size: 13px;
    }

    .status-tag {
      border-radius: var(--radius-full);
      font-size: 12px;
      padding: 2px 12px;
    }
  }

  .section-title {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 16px;
    font-weight: 600;
    margin-bottom: 16px;
    color: var(--color-text);
  }

  .section-icon {
    font-size: 18px;
    color: var(--color-text-secondary);
  }

  .file-count-tag {
    font-size: 11px;
    margin-left: 4px;
  }

  .status-tag-small {
    font-size: 11px;
    padding: 2px 8px;
    margin-left: 8px;
  }

  /* 执行日志部分 */
  .execution-logs-section {
    margin-bottom: 28px;
    background: var(--color-background-secondary);
    border-radius: var(--radius-lg);
    border: 1px solid var(--color-border);
    overflow: hidden;

    .logs-header {
      padding: 16px 20px;
      display: flex;
      justify-content: space-between;
      align-items: center;
      cursor: pointer;
      transition: background var(--transition-fast);

      &:hover {
        background: rgba(0, 0, 0, 0.02);
      }

      .section-title {
        margin: 0;
        display: flex;
        align-items: center;
      }

      .toggle-icon {
        font-size: 14px;
        color: var(--color-text-secondary);
        transition: transform var(--transition-fast);

        &.expanded {
          transform: rotate(180deg);
        }
      }
    }

    .logs-content {
      padding: 0 20px 20px;
    }

    .stats-summary {
      display: grid;
      grid-template-columns: repeat(3, 1fr);
      gap: 16px;
      margin-bottom: 24px;
      padding: 16px;
      background: white;
      border-radius: var(--radius-md);
      border: 1px solid var(--color-border-light);

      .stat-item {
        text-align: center;

        .label {
          display: block;
          font-size: 12px;
          color: var(--color-text-muted);
          margin-bottom: 4px;
        }

        .value {
          display: block;
          font-size: 20px;
          font-weight: 600;
          color: var(--color-primary);
        }
      }
    }

    .agent-timeline {
      position: relative;

      &::before {
        content: '';
        position: absolute;
        left: 16px;
        top: 12px;
        bottom: 12px;
        width: 2px;
        background: var(--color-border);
      }

      .timeline-item {
        position: relative;
        padding-left: 48px;
        padding-bottom: 20px;

        &:last-child {
          padding-bottom: 0;
        }

        .timeline-indicator {
          position: absolute;
          left: 8px;
          top: 2px;
          width: 20px;
          height: 20px;
          border-radius: 50%;
          background: white;
          display: flex;
          align-items: center;
          justify-content: center;
          border: 2px solid var(--color-border);

          .icon {
            font-size: 12px;

            &.success {
              color: var(--color-success);
            }

            &.failed {
              color: var(--color-error);
            }

            &.running {
              color: var(--color-primary);
            }
          }
        }

        &.success .timeline-indicator {
          border-color: var(--color-success);
        }

        &.failed .timeline-indicator {
          border-color: var(--color-error);
        }

        .timeline-content {
          background: white;
          padding: 12px 16px;
          border-radius: var(--radius-md);
          border: 1px solid var(--color-border-light);

          .timeline-header {
            display: flex;
            justify-content: space-between;
            align-items: center;
            margin-bottom: 4px;

            .agent-name {
              font-size: 14px;
              font-weight: 600;
              color: var(--color-text);
            }

            .duration {
              font-size: 13px;
              font-weight: 600;
              color: var(--color-primary);
            }
          }

          .timeline-time {
            font-size: 12px;
            color: var(--color-text-muted);
          }

          .error-message {
            margin-top: 8px;
            padding: 8px;
            background: rgba(255, 77, 79, 0.1);
            border-radius: var(--radius-md);
            font-size: 12px;
            color: var(--color-error);
            display: flex;
            align-items: flex-start;
            gap: 6px;

            .anticon {
              flex-shrink: 0;
              margin-top: 2px;
            }
          }
        }
      }
    }
  }

  /* 参考文件区域 */
  .reference-files-section {
    margin-bottom: 28px;
    background: var(--color-background-secondary);
    border-radius: var(--radius-lg);
    border: 1px solid var(--color-border);
    overflow: hidden;

    .ref-files-header {
      padding: 16px 20px;
      display: flex;
      justify-content: space-between;
      align-items: center;
      cursor: pointer;
      transition: background var(--transition-fast);

      &:hover {
        background: rgba(0, 0, 0, 0.02);
      }

      .section-title {
        margin: 0;
        display: flex;
        align-items: center;
      }

      .toggle-arrow {
        font-size: 12px;
        color: var(--color-text-muted);
        transition: transform var(--transition-fast);

        &.expanded {
          transform: rotate(180deg);
        }
      }
    }

    .ref-files-list {
      padding: 0 20px 16px;
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
      gap: 10px;
    }

    .ref-file-item {
      display: flex;
      align-items: center;
      gap: 12px;
      padding: 12px 14px;
      background: white;
      border-radius: var(--radius-md);
      border: 1px solid var(--color-border-light);
      transition: all var(--transition-fast);

      &:hover {
        border-color: var(--color-border);
        box-shadow: 0 1px 4px rgba(0, 0, 0, 0.04);
      }
    }

    .ref-file-icon {
      width: 36px;
      height: 36px;
      border-radius: var(--radius-md);
      background: var(--color-background-tertiary);
      display: flex;
      align-items: center;
      justify-content: center;
      font-size: 16px;
      color: var(--color-text-secondary);
      flex-shrink: 0;
    }

    .ref-file-info {
      flex: 1;
      min-width: 0;
    }

    .ref-file-name {
      font-size: 13px;
      font-weight: 500;
      color: var(--color-text);
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      margin-bottom: 4px;
    }

    .ref-file-meta {
      display: flex;
      align-items: center;
      gap: 8px;
    }

    .ref-file-size {
      font-size: 11px;
      color: var(--color-text-muted);
    }
  }

  /* 展开/收起动画 */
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
    max-height: 2000px;
  }

  .outline-section {
    margin-bottom: 28px;

    .outline-list {
      .outline-item {
        margin-bottom: 12px;
        padding: 16px;
        background: var(--color-background-secondary);
        border-radius: var(--radius-md);
        border: 1px solid var(--color-border-light);
        transition: all var(--transition-fast);

        &:hover {
          border-color: var(--color-border);
        }

        .outline-title {
          font-size: 14px;
          font-weight: 600;
          margin-bottom: 8px;
          color: var(--color-text);
        }

        .outline-points {
          margin: 0;
          padding-left: 18px;

          li {
            margin-bottom: 4px;
            color: var(--color-text-secondary);
            line-height: 1.6;
            font-size: 13px;
          }
        }
      }
    }
  }

  .content-section {
    margin-bottom: 28px;

    .markdown-content {
      line-height: 1.8;
      font-size: 15px;
      color: var(--color-text);

      :deep(h2) {
        font-size: 20px;
        font-weight: 600;
        margin: 28px 0 14px;
        padding-bottom: 10px;
        border-bottom: 1px solid var(--color-border);
        color: var(--color-text);
      }

      :deep(h3) {
        font-size: 17px;
        font-weight: 600;
        margin: 22px 0 10px;
        color: var(--color-text);
      }

      :deep(p) {
        margin-bottom: 14px;
        text-indent: 2em;
        color: var(--color-text);
      }

      :deep(ul), :deep(ol) {
        margin-bottom: 14px;
        padding-left: 2em;
      }

      :deep(li) {
        margin-bottom: 6px;
        color: var(--color-text);
      }

      :deep(img) {
        display: block;
        max-width: 100%;
        max-height: 600px;
        width: auto;
        height: auto;
        margin: 20px auto;
        border-radius: var(--radius-md);
        box-shadow: var(--shadow-md);
        object-fit: contain;
      }

      // Mermaid 图表特殊处理（SVG 格式）
      :deep(img[src$=".svg"]) {
        max-width: 800px;
        max-height: 500px;
      }
    }
  }

  .images-section {
    .images-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
      gap: 16px;

      .image-item {
        border-radius: var(--radius-md);
        overflow: hidden;
        border: 1px solid var(--color-border);
        transition: all var(--transition-normal);
        cursor: pointer;

        &:hover {
          border-color: var(--color-text-muted);
          box-shadow: var(--shadow-md);
        }

        img {
          width: 100%;
          height: 160px;
          object-fit: cover;
        }

        .image-info {
          padding: 12px;
          background: white;
          display: flex;
          justify-content: space-between;
          align-items: center;

          .badge {
            padding: 3px 10px;
            background: var(--color-text);
            color: white;
            border-radius: var(--radius-md);
            font-size: 11px;
            font-weight: 500;
          }

          .keywords {
            font-size: 11px;
            color: var(--color-text-muted);
          }
        }
      }
    }
  }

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
}

.comparison-view {
  margin-top: 16px;
  border-top: 2px solid var(--color-primary);
  padding-top: 16px;

  .comparison-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 16px;
    margin-bottom: 16px;

    @media (max-width: 768px) {
      grid-template-columns: 1fr;
    }
  }

  .old-panel, .new-panel {
    border-radius: var(--radius-md);
    overflow: hidden;
    border: 1px solid var(--color-border);
  }

  .panel-title {
    padding: 8px 14px;
    margin: 0;
    font-size: 13px;
    font-weight: 600;
  }

  .old-title {
    background: #fff2f0;
    color: #cf1322;
  }

  .new-title {
    background: #f6ffed;
    color: #389e0d;
  }

  .panel-content {
    padding: 12px 14px;
    max-height: 400px;
    overflow-y: auto;
    background: white;
    font-size: 14px;
  }

  .comparison-actions {
    display: flex;
    gap: 8px;
    justify-content: flex-end;
  }
}

@media (max-width: 768px) {
  .article-detail-page {
    .article-card {
      :deep(.ant-card-body) {
        padding: 24px;
      }
    }

    .title-section {
      .main-title {
        font-size: 22px;
      }

      .sub-title {
        font-size: 14px;
      }
    }
  }
}
</style>
