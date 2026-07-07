<template>
  <div :class="['chapter-card', `status-${chapter.status}`]">
    <!-- 章节头部 -->
    <div class="chapter-header">
      <span class="chapter-number">{{ chapter.section }}</span>
      <h2 class="chapter-title">{{ chapter.title }}</h2>
      <span v-if="chapter.status === 'generating'" class="chapter-badge generating">
        <LoadingOutlined /> 生成中
      </span>
      <span v-else-if="chapter.status === 'content_done'" class="chapter-badge analyzing">
        <PictureOutlined /> 分析配图
      </span>
      <span v-else-if="chapter.status === 'images_done'" class="chapter-badge done">
        <CheckCircleOutlined /> 完成
      </span>
      <span v-else-if="chapter.status === 'pending'" class="chapter-badge pending">
        <ClockCircleOutlined /> 等待中
      </span>
    </div>

    <!-- 章节正文 -->
    <div v-if="chapter.content" class="chapter-content">
      <div v-html="markdownToHtml(chapter.content)" class="markdown-body"></div>
      <span v-if="chapter.status === 'generating'" class="typing-cursor">|</span>
    </div>

    <!-- 空状态提示 -->
    <div v-else-if="chapter.status === 'generating'" class="chapter-empty">
      <a-spin size="small" />
      <span>AI 正在撰写本章...</span>
    </div>

    <!-- 等待中 -->
    <div v-else-if="chapter.status === 'pending'" class="chapter-empty">
      <ClockCircleOutlined />
      <span>等待生成...</span>
    </div>

    <!-- 章节配图 -->
    <div v-if="chapter.images.length > 0" class="chapter-images">
      <img
        v-for="img in chapter.images"
        :key="img.placeholderId"
        :src="img.url"
        :alt="img.description"
        class="chapter-image"
      />
    </div>

    <!-- 配图生成中占位 -->
    <div
      v-if="chapter.status === 'content_done' && chapter.imageRequirements?.length > 0"
      class="chapter-image-loading"
    >
      <a-spin size="small" />
      <span>正在为本章生成配图...</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import {
  LoadingOutlined,
  PictureOutlined,
  CheckCircleOutlined,
  ClockCircleOutlined,
} from '@ant-design/icons-vue'
import { marked } from 'marked'

export interface ChapterData {
  section: number
  title: string
  content: string
  status: 'pending' | 'generating' | 'content_done' | 'images_done'
  images: Array<{
    url: string
    description: string
    placeholderId: string
  }>
  imageRequirements?: Array<any>
}

const props = defineProps<{
  chapter: ChapterData
}>()

const markdownToHtml = (markdown: string): string => {
  return marked(markdown) as string
}
</script>

<style scoped lang="scss">
.chapter-card {
  background: white;
  border-radius: var(--radius-lg);
  border: 1px solid var(--color-border);
  padding: 24px;
  transition: all var(--transition-normal);
  position: relative;
  overflow: hidden;

  &:hover {
    box-shadow: var(--shadow-md);
  }

  &.status-generating {
    border-color: var(--color-primary);
    box-shadow: 0 0 0 1px rgba(34, 197, 94, 0.15);
  }

  &.status-content_done {
    border-color: #faad14;
  }

  &.status-images_done {
    border-color: var(--color-primary);
    background: linear-gradient(135deg, rgba(34, 197, 94, 0.02) 0%, white 100%);
  }

  &.status-pending {
    opacity: 0.6;
    border-style: dashed;
  }
}

/* 章节头部 */
.chapter-header {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--color-border-light);
}

.chapter-number {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: var(--color-primary);
  color: white;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
  font-weight: 700;
  flex-shrink: 0;

  .status-pending & {
    background: var(--color-border);
    color: var(--color-text-muted);
  }
}

.chapter-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text);
  margin: 0;
  flex: 1;
  min-width: 0;
}

.chapter-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 10px;
  border-radius: var(--radius-full);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;

  &.generating {
    background: rgba(34, 197, 94, 0.1);
    color: var(--color-primary-dark);
  }

  &.analyzing {
    background: rgba(250, 173, 20, 0.1);
    color: #d48806;
  }

  &.done {
    background: rgba(34, 197, 94, 0.1);
    color: var(--color-primary-dark);
  }

  &.pending {
    background: var(--color-background-tertiary);
    color: var(--color-text-muted);
  }
}

/* 章节正文 */
.chapter-content {
  line-height: 1.8;
}

.markdown-body {
  line-height: 1.8;
  font-size: 15px;
  color: var(--color-text);

  :deep(h2) {
    font-size: 18px;
    font-weight: 600;
    margin: 16px 0 10px;
    padding-bottom: 8px;
    border-bottom: 1px solid var(--color-border);
    color: var(--color-text);
  }

  :deep(p) {
    margin-bottom: 12px;
    text-indent: 2em;
  }

  :deep(img) {
    display: block;
    max-width: 100%;
    max-height: 400px;
    width: auto;
    height: auto;
    margin: 16px auto;
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-sm);
    object-fit: contain;
  }
}

.typing-cursor {
  display: inline-block;
  animation: blink 1s infinite;
  color: var(--color-primary);
  font-weight: bold;
  font-size: 18px;
}

/* 空状态 */
.chapter-empty {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 20px;
  color: var(--color-text-muted);
  font-size: 13px;
}

/* 配图区域 */
.chapter-images {
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--color-border-light);
}

.chapter-image {
  display: block;
  max-width: 100%;
  max-height: 400px;
  width: auto;
  height: auto;
  margin: 12px auto;
  border-radius: var(--radius-md);
  box-shadow: var(--shadow-sm);
  object-fit: contain;
}

/* 配图加载中 */
.chapter-image-loading {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 16px;
  padding: 12px 16px;
  background: rgba(250, 173, 20, 0.05);
  border-radius: var(--radius-md);
  font-size: 13px;
  color: #d48806;
}

@keyframes blink {
  0%, 50% { opacity: 1; }
  51%, 100% { opacity: 0; }
}
</style>
