/**
 * 文章相关常量定义
 */

// 文章状态枚举
export enum ArticleStatus {
  PENDING = 'PENDING',
  PROCESSING = 'PROCESSING',
  COMPLETED = 'COMPLETED',
  FAILED = 'FAILED',
}

// 状态文本映射
export const STATUS_TEXT_MAP: Record<string, string> = {
  [ArticleStatus.PENDING]: '等待中',
  [ArticleStatus.PROCESSING]: '生成中',
  [ArticleStatus.COMPLETED]: '已完成',
  [ArticleStatus.FAILED]: '失败',
}

// 状态颜色映射（用于 Ant Design Tag）
export const STATUS_TAG_COLOR_MAP: Record<string, string> = {
  [ArticleStatus.PENDING]: 'default',
  [ArticleStatus.PROCESSING]: 'processing',
  [ArticleStatus.COMPLETED]: 'success',
  [ArticleStatus.FAILED]: 'error',
}

// 状态颜色映射（用于自定义样式）
export const STATUS_COLOR_MAP: Record<string, string> = {
  [ArticleStatus.PENDING]: '#6B7280',
  [ArticleStatus.PROCESSING]: '#3B82F6',
  [ArticleStatus.COMPLETED]: '#22C55E',
  [ArticleStatus.FAILED]: '#EF4444',
}

// 文章创作相关
export const MAX_TOPIC_LENGTH = 500
export const DEFAULT_TOTAL_IMAGES = 5

// 参考文件相关常量
/** 单个文件最大大小：10 MB */
export const MAX_FILE_SIZE = 10 * 1024 * 1024
/** 单次请求总文件大小上限：50 MB */
export const MAX_TOTAL_FILE_SIZE = 50 * 1024 * 1024
/** 单任务最多关联文件数 */
export const MAX_FILE_COUNT = 10

/** 支持的参考文件类型 */
export const SUPPORTED_FILE_TYPES = {
  IMAGE: {
    label: '图片',
    extensions: ['.png', '.jpg', '.jpeg', '.webp', '.gif'],
    mimeTypes: ['image/png', 'image/jpeg', 'image/webp', 'image/gif'],
  },
  DOCUMENT: {
    label: '文档',
    extensions: ['.docx', '.md', '.txt'],
    mimeTypes: [
      'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      'text/markdown',
      'text/x-markdown',
      'text/plain',
    ],
  },
  TABLE: {
    label: '表格',
    extensions: ['.csv', '.xlsx'],
    mimeTypes: [
      'text/csv',
      'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    ],
  },
}

/** 根据文件名/扩展名获取文件分类 */
export const getFileCategory = (fileName: string): string | null => {
  const ext = '.' + fileName.split('.').pop()?.toLowerCase()
  for (const [category, config] of Object.entries(SUPPORTED_FILE_TYPES)) {
    if (config.extensions.includes(ext)) {
      return category
    }
  }
  return null
}

/** 检查 MIME 类型是否受支持 */
export const isMimeTypeSupported = (mimeType: string): boolean => {
  for (const config of Object.values(SUPPORTED_FILE_TYPES)) {
    if (config.mimeTypes.includes(mimeType)) {
      return true
    }
  }
  return false
}

/** 参考文件类型显示配置 */
export const FILE_TYPE_CONFIG: Record<string, { label: string; color: string; icon: string }> = {
  IMAGE: { label: '图片', color: '#3B82F6', icon: 'file-image' },
  DOCUMENT: { label: '文档', color: '#22C55E', icon: 'file-text' },
  TABLE: { label: '表格', color: '#F59E0B', icon: 'table' },
}

/** 格式化文件大小 */
export const formatFileSize = (bytes: number): string => {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

// 状态筛选选项
export const STATUS_OPTIONS = [
  { value: '', label: '全部状态' },
  { value: ArticleStatus.COMPLETED, label: '已完成' },
  { value: ArticleStatus.PROCESSING, label: '生成中' },
  { value: ArticleStatus.PENDING, label: '等待中' },
  { value: ArticleStatus.FAILED, label: '失败' },
]
