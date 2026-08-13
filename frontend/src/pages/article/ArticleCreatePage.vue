<template>
  <div class="article-create-page">
    <!-- 三栏布局容器 -->
    <div class="create-layout">
      <!-- 左侧：智能体流程可视化 -->
      <aside class="sidebar-left">
        <div class="sidebar-header">
          <h3 class="sidebar-title">创作流程</h3>
          <p class="sidebar-subtitle">智能体协作可视化</p>
        </div>

        <div class="flow-timeline">
          <div
            v-for="(step, index) in agentSteps"
            :key="index"
            :class="['flow-item', {
              'active': currentStep === index,
              'completed': currentStep > index,
              'pending': currentStep < index
            }]"
          >
            <div class="flow-indicator">
              <LoadingOutlined v-if="currentStep === index && isCreating" class="spin-icon" />
              <CheckCircleOutlined v-else-if="currentStep > index" />
              <span v-else class="step-number">{{ index + 1 }}</span>
            </div>
            <div class="flow-content">
              <div class="flow-title">{{ step.title }}</div>
              <div class="flow-desc">{{ step.description }}</div>
              <div v-if="currentStep === index && isCreating" class="flow-status">
                <span class="status-dot"></span>
                执行中...
              </div>
            </div>
          </div>
        </div>

      </aside>

      <!-- 中间：主内容区 -->
      <main ref="mainContentRef" class="main-content">
        <!-- 阶段切换（带过渡动画） -->
        <Transition name="fade-slide" mode="out-in">
          <!-- 输入状态 -->
          <div v-if="currentPhase === 'INPUT'" key="input" class="input-state">
          <div class="input-card">
            <div class="input-header">
              <h1 class="input-title">创作新文章</h1>
              <p class="input-subtitle">输入选题，AI 帮你生成爆款文章</p>
            </div>

            <div class="input-area">
              <a-textarea
                v-model:value="topic"
                placeholder="请输入您想创作的文章选题，例如：2026年AI如何改变职场"
                :rows="6"
                :maxlength="500"
                show-count
                class="topic-textarea"
              />

              <!-- 文章风格选择 -->
              <div class="style-section">
                <div class="section-header">
                  <span class="section-title">文章风格</span>
                  <span class="section-tip">（不选择使用默认风格）</span>
                </div>
                <a-radio-group v-model:value="selectedStyle" class="style-group">
                  <a-radio value="">默认</a-radio>
                  <a-radio value="tech">科技风格</a-radio>
                  <a-radio value="emotional">情感风格</a-radio>
                  <a-radio value="educational">教育风格</a-radio>
                  <a-radio value="humorous">轻松幽默</a-radio>
                </a-radio-group>
              </div>

              <!-- 配图方式选择 -->
              <div class="image-methods-section">
                <div class="section-header">
                  <span class="section-title">配图方式</span>
                  <span class="section-tip">（不选择表示支持所有方式）</span>
                </div>
                <a-checkbox-group v-model:value="selectedImageMethods" class="methods-group">
                  <a-checkbox value="PEXELS">Pexels</a-checkbox>
                  <a-tooltip :title="isVip ? '' : '仅限 VIP 会员'">
                    <a-checkbox value="NANO_BANANA" :disabled="!isVip">
                      AI 生图
                      <CrownOutlined v-if="!isVip" class="vip-icon" />
                    </a-checkbox>
                  </a-tooltip>
                  <a-checkbox value="MERMAID">Mermaid</a-checkbox>
                  <a-checkbox value="ICONIFY">Iconify</a-checkbox>
                  <a-checkbox value="EMOJI_PACK">表情包</a-checkbox>
                  <a-tooltip :title="isVip ? '' : '仅限 VIP 会员'">
                    <a-checkbox value="SVG_DIAGRAM" :disabled="!isVip">
                      SVG
                      <CrownOutlined v-if="!isVip" class="vip-icon" />
                    </a-checkbox>
                  </a-tooltip>
                </a-checkbox-group>
                <div v-if="!isVip" class="vip-notice">
                  <CrownOutlined />
                  <span>AI 生图和 SVG 图表为 VIP 专属功能，</span>
                  <RouterLink to="/vip" class="upgrade-link">立即升级</RouterLink>
                </div>
              </div>

              <!-- 参考文件上传 -->
              <div class="file-upload-section">
                <div class="section-header">
                  <span class="section-title">参考素材</span>
                  <span class="section-tip">（可选，上传参考资料帮助 AI 创作更精准的内容）</span>
                </div>

                <!-- 拖拽上传区域 -->
                <a-upload-dragger
                  v-model:fileList="fileList"
                  :multiple="true"
                  :max-count="MAX_FILE_COUNT"
                  :before-upload="beforeFileUpload"
                  :accept="acceptedFileTypes"
                  :show-upload-list="false"
                  :disabled="fileList.length >= MAX_FILE_COUNT"
                  class="file-dragger"
                  @change="handleFileChange"
                >
                  <div class="dragger-content">
                    <p class="dragger-icon">
                      <InboxOutlined />
                    </p>
                    <p class="dragger-text">点击或拖拽文件到此区域上传</p>
                    <p class="dragger-hint">
                      支持图片 (PNG/JPG/WebP/GIF)、文档 (DOCX/MD/TXT)、表格 (CSV/XLSX)
                      <br />单个文件 ≤10MB，最多 {{ MAX_FILE_COUNT }} 个文件，总计 ≤50MB
                    </p>
                  </div>
                </a-upload-dragger>

                <!-- 已选文件列表 -->
                <div v-if="fileList.length > 0" class="file-list">
                  <div class="file-list-header">
                    <span class="file-count">已选择 {{ fileList.length }}/{{ MAX_FILE_COUNT }} 个文件</span>
                    <span class="file-total-size">总计 {{ formatFileSize(totalFileSize) }}</span>
                    <a-button type="link" size="small" danger @click="clearAllFiles">清空全部</a-button>
                  </div>
                  <div
                    v-for="file in fileList"
                    :key="file.uid"
                    :class="['file-item', { 'file-error': fileErrors[file.uid] }]"
                  >
                    <div class="file-item-info">
                      <span :class="['file-type-badge', getFileCategory(file.name)?.toLowerCase()]">
                        {{ FILE_TYPE_CONFIG[getFileCategory(file.name) ?? '']?.label || '文件' }}
                      </span>
                      <span class="file-name" :title="file.name">{{ file.name }}</span>
                      <span class="file-size">{{ formatFileSize(file.size || 0) }}</span>
                    </div>
                    <div class="file-item-actions">
                      <a-tag v-if="fileErrors[file.uid]" color="error" class="file-error-tag">
                        {{ fileErrors[file.uid] }}
                      </a-tag>
                      <a-button
                        type="text"
                        danger
                        size="small"
                        @click="removeFile(file)"
                        :disabled="isCreating"
                      >
                        <template #icon><DeleteOutlined /></template>
                      </a-button>
                    </div>
                  </div>
                </div>
              </div>

              <a-button
                type="primary"
                size="large"
                :loading="isCreating"
                :disabled="!topic.trim() || !hasQuota"
                @click="startCreate"
                class="create-btn"
              >
                <template #icon>
                  <RocketOutlined />
                </template>
                开始创作
              </a-button>
              <div v-if="!hasQuota" class="quota-warning">
                <WarningOutlined />
                <span>配额已用完，无法创建文章</span>
                <a-button type="link" size="small" class="quota-checkin-btn" @click="checkInStore.openModal()">
                  去签到
                </a-button>
              </div>
            </div>
          </div>
          </div>

          <!-- 标题生成中 -->
          <div v-else-if="currentPhase === 'TITLE_GENERATING'" key="title-generating" class="loading-stage">
            <a-spin size="large" />
            <h3>AI 正在生成标题方案...</h3>
            <p>稍等片刻，即将为您呈现多个精彩标题</p>
          </div>

          <!-- 标题选择阶段 -->
          <TitleSelectingStage
            v-else-if="currentPhase === 'TITLE_SELECTING'"
            key="title-selecting"
            :title-options="titleOptions"
            :loading="confirmLoading"
            @confirm="handleConfirmTitle"
          />

          <!-- 大纲生成中（流式展示） -->
          <div v-else-if="currentPhase === 'OUTLINE_GENERATING'" key="outline-generating" class="outline-generating-state">
            <!-- 标题预览 -->
            <div v-if="article.mainTitle" class="preview-header">
              <h1 class="article-title">{{ article.mainTitle }}</h1>
              <p class="article-subtitle">{{ article.subTitle }}</p>
            </div>

            <!-- 大纲流式展示 -->
            <div class="outline-preview">
              <div class="section-label">
                <BulbOutlined />
                <span>AI 正在规划文章大纲</span>
                <span class="typing-cursor">|</span>
              </div>
              <div v-if="parsedOutline.length > 0" class="outline-list">
                <div
                  v-for="item in parsedOutline"
                  :key="item.section"
                  class="outline-item fade-in"
                >
                  <div class="outline-title">{{ item.section }}. {{ item.title }}</div>
                  <ul class="outline-points">
                    <li v-for="(point, idx) in item.points" :key="idx">{{ point }}</li>
                  </ul>
                </div>
              </div>
              <div v-else class="outline-loading">
                <a-spin />
                <span>正在构建文章结构...</span>
              </div>
            </div>
          </div>

          <!-- 大纲编辑阶段 -->
          <OutlineEditingStage
            v-else-if="currentPhase === 'OUTLINE_EDITING'"
            key="outline-editing"
            :outline="outline"
            :loading="confirmLoading"
            :task-id="taskId"
            @confirm="handleConfirmOutline"
          />

          <!-- 正文生成阶段 -->
          <div v-else-if="currentPhase === 'CONTENT_GENERATING'" key="content-generating" class="creating-state">
          <!-- 标题预览 -->
          <div v-if="article.mainTitle" class="preview-header">
            <h1 class="article-title">{{ article.mainTitle }}</h1>
            <p class="article-subtitle">{{ article.subTitle }}</p>
          </div>

          <!-- 大纲预览（流式解析展示） -->
          <div v-if="outlineRaw" class="outline-preview">
            <div class="section-label">
              <BulbOutlined />
              <span>文章大纲</span>
              <span v-if="isOutlineStreaming" class="typing-cursor">|</span>
            </div>
            <div class="outline-list">
              <div
                v-for="item in parsedOutline"
                :key="item.section"
                class="outline-item"
              >
                <div class="outline-title">{{ item.section }}. {{ item.title }}</div>
                <ul class="outline-points">
                  <li v-for="(point, idx) in item.points" :key="idx">{{ point }}</li>
                </ul>
              </div>
            </div>
          </div>

          <!-- 章节卡片布局（章节并行模式） -->
          <div v-if="isChapterParallelMode && chapterStates.size > 0" class="chapters-container">
            <ChapterCard
              v-for="chapter in sortedChapters"
              :key="chapter.section"
              :chapter="chapter"
            />
          </div>

          <!-- 正文预览（流式输出 - 传统串行模式） -->
          <div v-if="!isChapterParallelMode && article.content" class="content-preview">
            <div v-html="markdownToHtml(article.content)" class="markdown-body"></div>
            <span v-if="isStreaming" class="typing-cursor">|</span>
          </div>

          <!-- 配图进度 -->
          <div v-if="currentStep >= 2 && imageProgress > 0" class="image-progress-box">
            <div class="progress-header">
              <PictureOutlined />
              <span>正在生成配图</span>
            </div>
            <a-progress :percent="imageProgress" status="active" :stroke-color="{ from: '#22C55E', to: '#16A34A' }" />
            <p class="progress-hint">{{ imageCount }}/{{ totalImages }} 张图片已完成</p>
          </div>

          <!-- 加载占位 -->
          <div v-if="currentStep === 0 && !article.mainTitle && !isChapterParallelMode" class="loading-placeholder">
            <a-spin size="large" />
            <p>AI 正在构思标题...</p>
          </div>
          </div>

          <!-- 创作完成 -->
          <div v-else-if="currentPhase === 'COMPLETED'" key="completed" class="completed-state">
          <div class="success-header">
            <CheckCircleFilled class="success-icon" />
            <span>文章创作完成！</span>
          </div>

          <!-- 生成统计横幅 -->
          <div v-if="generationStats" class="stats-banner">
            <div class="stats-banner-item">
              <ClockCircleOutlined />
              <span class="stats-banner-label">耗时</span>
              <span class="stats-banner-value">{{ formatDuration(generationStats.durationMs) }}</span>
            </div>
            <div class="stats-banner-item">
              <ThunderboltOutlined />
              <span class="stats-banner-label">Token</span>
              <span class="stats-banner-value">{{ generationStats.totalTokens.toLocaleString() }}</span>
            </div>
            <div v-if="generationStats.toolCalls && generationStats.toolCalls.length > 0" class="stats-banner-item">
              <ToolOutlined />
              <span class="stats-banner-label">工具调用</span>
              <span class="stats-banner-value">{{ generationStats.toolCalls.length }} 次 ({{ generationStats.toolCalls.map(t => formatToolName(t.toolName)).join(', ') }})</span>
            </div>
          </div>

          <div class="preview-header">
            <h1 class="article-title">{{ article.mainTitle }}</h1>
            <p class="article-subtitle">{{ article.subTitle }}</p>
          </div>
          <div class="content-preview">
            <div v-html="markdownToHtml(article.fullContent || article.content || '')" class="markdown-body"></div>
          </div>
          </div>
        </Transition>
      </main>

      <!-- 右侧：辅助面板 -->
      <aside class="sidebar-right">
        <!-- 配额信息 -->
        <div v-if="currentPhase === 'INPUT'" class="panel-section quota-section">
          <h4 class="panel-title">
            <CrownOutlined />
            创作配额
          </h4>
          <div v-if="isAdmin" class="quota-admin">
            <span class="quota-badge admin">管理员</span>
            <span class="quota-text">无限次</span>
          </div>
          <div v-else-if="isVip" class="quota-admin">
            <span class="quota-badge vip">VIP 会员</span>
            <span class="quota-text">无限次</span>
          </div>
          <div v-else class="quota-info">
            <div class="quota-display">
              <span class="quota-number" :class="{ 'low': quota <= 1, 'empty': quota === 0 }">{{ quota }}</span>
              <span class="quota-unit">次</span>
            </div>
            <div class="quota-label">剩余可用</div>
            <a-progress
              :percent="quotaPercent"
              :show-info="false"
              :stroke-color="quota <= 1 ? '#ff4d4f' : '#22C55E'"
              size="small"
              class="quota-progress"
            />
          </div>
        </div>

        <!-- 热门选题 -->
        <div v-if="currentPhase === 'INPUT'" class="panel-section">
          <h4 class="panel-title">
            <BulbOutlined />
            热门选题
          </h4>
          <div class="hot-tags">
            <span
              v-for="example in exampleTopics"
              :key="example"
              class="hot-tag"
              @click="topic = example"
            >
              {{ example }}
            </span>
          </div>
        </div>

        <!-- 创作技巧 -->
        <div v-if="currentPhase === 'INPUT'" class="panel-section">
          <h4 class="panel-title">
            <StarOutlined />
            爆款技巧
          </h4>
          <div class="tips-list">
            <div class="tip-item">
              <div class="tip-icon">1</div>
              <div class="tip-content">
                <div class="tip-title">抓住痛点</div>
                <div class="tip-desc">直击用户最关心的问题</div>
              </div>
            </div>
            <div class="tip-item">
              <div class="tip-icon">2</div>
              <div class="tip-content">
                <div class="tip-title">制造悬念</div>
                <div class="tip-desc">让读者产生好奇心</div>
              </div>
            </div>
            <div class="tip-item">
              <div class="tip-icon">3</div>
              <div class="tip-content">
                <div class="tip-title">数字吸引</div>
                <div class="tip-desc">使用具体数据增加说服力</div>
              </div>
            </div>
          </div>
        </div>

        <!-- 创作进行中的提示（所有创作阶段） -->
        <div v-if="isCreating || currentPhase === 'TITLE_SELECTING' || currentPhase === 'OUTLINE_EDITING'" class="panel-section">
          <h4 class="panel-title">
            <ClockCircleOutlined />
            创作进度
          </h4>
          <div class="progress-info">
            <div class="progress-step">
              <span class="step-label">当前步骤</span>
              <span class="step-value">{{ agentSteps[currentStep]?.title }}</span>
            </div>
            <div class="progress-step">
              <span class="step-label">已完成</span>
              <span class="step-value">{{ currentStep }}/{{ agentSteps.length }}</span>
            </div>
          </div>
          <div v-if="isCreating" class="progress-tip">
            <InfoCircleOutlined />
            <span>AI 正在努力创作中，请耐心等待...</span>
          </div>
          <div v-else class="progress-tip waiting">
            <InfoCircleOutlined />
            <span>等待您的确认...</span>
          </div>
        </div>

        <!-- 实时执行日志 -->
        <div v-if="realtimeLogs.length > 0" class="panel-section realtime-logs-section">
          <h4 class="panel-title">
            <FileTextOutlined />
            执行日志
          </h4>
          <div class="logs-container">
            <div
              v-for="(log, index) in realtimeLogs"
              :key="index"
              :class="['log-entry', log.level]"
            >
              <span class="log-time">{{ formatLogTime(log.timestamp) }}</span>
              <span class="log-message">{{ log.message }}</span>
            </div>
          </div>
        </div>

        <!-- 当前选题提示 -->
        <div v-if="currentPhase !== 'INPUT' && currentPhase !== 'COMPLETED' && topic" class="panel-section">
          <h4 class="panel-title">
            <BulbOutlined />
            创作选题
          </h4>
          <div class="topic-display">
            <p>{{ topic }}</p>
          </div>
        </div>

        <!-- 阶段提示 -->
        <div v-if="currentPhase === 'TITLE_GENERATING'" class="panel-section tips-section">
          <h4 class="panel-title">
            <StarOutlined />
            提示
          </h4>
          <div class="tips-list">
            <div class="tip-item">
              <div class="tip-icon">💡</div>
              <div class="tip-content">
                <div class="tip-desc">AI 正在分析您的选题，生成多个吸引眼球的标题方案</div>
              </div>
            </div>
          </div>
        </div>

        <div v-if="currentPhase === 'TITLE_SELECTING'" class="panel-section tips-section">
          <h4 class="panel-title">
            <StarOutlined />
            提示
          </h4>
          <div class="tips-list">
            <div class="tip-item">
              <div class="tip-icon">✅</div>
              <div class="tip-content">
                <div class="tip-desc">选择最符合您期望的标题，或添加补充描述让 AI 更好地理解您的需求</div>
              </div>
            </div>
          </div>
        </div>

        <div v-if="currentPhase === 'OUTLINE_GENERATING'" class="panel-section tips-section">
          <h4 class="panel-title">
            <StarOutlined />
            提示
          </h4>
          <div class="tips-list">
            <div class="tip-item">
              <div class="tip-icon">📝</div>
              <div class="tip-content">
                <div class="tip-desc">AI 正在为您规划文章结构，构建清晰的章节脉络</div>
              </div>
            </div>
          </div>
        </div>

        <div v-if="currentPhase === 'OUTLINE_EDITING'" class="panel-section tips-section">
          <h4 class="panel-title">
            <StarOutlined />
            编辑技巧
          </h4>
          <div class="tips-list">
            <div class="tip-item">
              <div class="tip-icon">1</div>
              <div class="tip-content">
                <div class="tip-title">拖动排序</div>
                <div class="tip-desc">点击章节左侧拖动图标可调整章节顺序</div>
              </div>
            </div>
            <div class="tip-item">
              <div class="tip-icon">2</div>
              <div class="tip-content">
                <div class="tip-title">AI 助手</div>
                <div class="tip-desc">使用 AI 助手快速修改大纲结构</div>
              </div>
            </div>
            <div class="tip-item">
              <div class="tip-icon">3</div>
              <div class="tip-content">
                <div class="tip-title">添加章节</div>
                <div class="tip-desc">根据需要添加或删除章节和要点</div>
              </div>
            </div>
          </div>
        </div>

        <!-- 操作按钮 -->
        <div v-if="currentPhase === 'COMPLETED'" class="panel-section">
          <h4 class="panel-title">
            <ThunderboltOutlined />
            快捷操作
          </h4>
          <div class="action-list">
            <a-button block @click="copyContent" class="action-btn">
              <CopyOutlined />
              复制全文
            </a-button>
            <a-button block @click="viewArticle" class="action-btn">
              <EyeOutlined />
              查看详情
            </a-button>
            <a-button block type="primary" @click="resetCreate" class="action-btn primary">
              <RedoOutlined />
              再创作一篇
            </a-button>
          </div>
        </div>

        <!-- 完成后的统计 -->
        <div v-if="currentPhase === 'COMPLETED'" class="panel-section stats-section">
          <h4 class="panel-title">
            <BarChartOutlined />
            文章统计
          </h4>
          <div class="stats-grid">
            <div class="stat-item">
              <div class="stat-value">{{ (article.fullContent || article.content || '').length.toLocaleString() }}</div>
              <div class="stat-label">字数</div>
            </div>
            <div class="stat-item">
              <div class="stat-value">{{ article.images?.length || 0 }}</div>
              <div class="stat-label">配图</div>
            </div>
            <div v-if="generationStats" class="stat-item">
              <div class="stat-value">{{ formatDuration(generationStats.durationMs) }}</div>
              <div class="stat-label">耗时</div>
            </div>
            <div v-if="generationStats" class="stat-item">
              <div class="stat-value">{{ generationStats.totalTokens.toLocaleString() }}</div>
              <div class="stat-label">Token</div>
            </div>
          </div>
          <!-- 工具调用明细 -->
          <div v-if="generationStats && generationStats.toolCalls && generationStats.toolCalls.length > 0" class="tool-calls-list">
            <div class="tool-calls-title">工具调用明细</div>
            <div v-for="(tc, idx) in generationStats.toolCalls" :key="idx" class="tool-call-item">
              <span class="tool-call-name">{{ formatToolName(tc.toolName) }}</span>
              <span class="tool-call-agent">{{ tc.agentName }}</span>
            </div>
          </div>
        </div>

        <!-- 底部帮助链接 -->
        <div class="panel-footer">
          <a class="help-link">
            <QuestionCircleOutlined />
            使用帮助
          </a>
          <a class="help-link">
            <MessageOutlined />
            反馈建议
          </a>
        </div>
      </aside>
    </div>

    <!-- 错误提示 -->
    <a-modal
      v-model:open="errorVisible"
      title="创作失败"
      @ok="errorVisible = false"
    >
      <p>{{ errorMessage }}</p>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onBeforeUnmount, onMounted, nextTick, computed } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { message } from 'ant-design-vue'
import { useLoginUserStore } from '@/stores/loginUser'
import {
  RocketOutlined,
  LoadingOutlined,
  CheckCircleOutlined,
  CheckCircleFilled,
  CopyOutlined,
  EyeOutlined,
  RedoOutlined,
  ThunderboltOutlined,
  BulbOutlined,
  StarOutlined,
  ClockCircleOutlined,
  InfoCircleOutlined,
  BarChartOutlined,
  QuestionCircleOutlined,
  MessageOutlined,
  PictureOutlined,
  WarningOutlined,
  CrownOutlined,
  FileTextOutlined,
  ToolOutlined,
  InboxOutlined,
  DeleteOutlined
} from '@ant-design/icons-vue'
import { createArticle, createArticleWithFiles, confirmTitle, confirmOutline } from '@/api/articleController'
import { connectSSE, closeSSE, type SSEMessage } from '@/utils/sse'
import { isAdmin as checkIsAdmin, isVip as checkIsVip, hasQuota as checkHasQuota } from '@/utils/permission'
import { useCheckInStore } from '@/stores/checkIn.ts'
import { DEFAULT_QUOTA } from '@/constants/user'
import { marked } from 'marked'
import TitleSelectingStage from './components/TitleSelectingStage.vue'
import OutlineEditingStage from './components/OutlineEditingStage.vue'
import ChapterCard from './components/ChapterCard.vue'
import type { ChapterData } from './components/ChapterCard.vue'
import {
  MAX_FILE_COUNT,
  MAX_FILE_SIZE,
  MAX_TOTAL_FILE_SIZE,
  SUPPORTED_FILE_TYPES,
  FILE_TYPE_CONFIG,
  getFileCategory,
  isMimeTypeSupported,
  formatFileSize,
} from '@/constants/article'
import type { UploadChangeParam, UploadFile } from 'ant-design-vue'

const router = useRouter()
const route = useRoute()
const loginUserStore = useLoginUserStore()
const checkInStore = useCheckInStore()

// 配额相关计算属性
const isAdmin = computed(() => checkIsAdmin(loginUserStore.loginUser))
const isVip = computed(() => checkIsVip(loginUserStore.loginUser))
const quota = computed(() => loginUserStore.loginUser.quota ?? 0)
const hasQuota = computed(() => checkHasQuota(loginUserStore.loginUser))
// 进度条百分比（签到后 quota 可能超过默认值 5，封顶 100% 防溢出）
const quotaPercent = computed(() => Math.min((quota.value / DEFAULT_QUOTA) * 100, 100))

// 智能体步骤（升级：章节并行模式）
const agentSteps = [
  { title: '生成标题', description: 'AI 分析选题，生成吸睛标题' },
  { title: '规划大纲', description: '构建文章结构，理清脉络' },
  { title: '章节并行生成', description: '多章节同时写作+配图' },
  { title: '图文合成', description: '按章节合并，完美呈现' },
]

// 示例选题
const exampleTopics = [
  '2026年AI如何改变职场',
  '程序员如何提升竞争力',
  '远程办公的利与弊',
  '如何培养深度思考',
  '新能源汽车趋势',
  '健康饮食指南',
]

// 阶段状态
const currentPhase = ref<string>('INPUT')  // INPUT, TITLE_SELECTING, OUTLINE_EDITING, CONTENT_GENERATING, COMPLETED

// 状态
const topic = ref('')
const selectedStyle = ref('')  // 选中的文章风格（空字符串表示默认）
const selectedImageMethods = ref<string[]>([])  // 选中的配图方式（空数组表示全部）

// 参考文件相关状态
const fileList = ref<UploadFile[]>([])
const fileErrors = reactive<Record<string, string>>({})
const acceptedFileTypes = computed(() => {
  const types: string[] = []
  for (const config of Object.values(SUPPORTED_FILE_TYPES)) {
    types.push(...config.extensions.map(e => '.' + e.replace('.', '')))
    types.push(...config.mimeTypes)
  }
  return types.join(',')
})
const totalFileSize = computed(() => {
  return fileList.value.reduce((sum, f) => sum + (f.size || 0), 0)
})

// 文件上传前的校验
const beforeFileUpload = (file: UploadFile): boolean => {
  // 检查文件数量
  if (fileList.value.length >= MAX_FILE_COUNT) {
    fileErrors[file.uid] = `最多上传 ${MAX_FILE_COUNT} 个文件`
    return false
  }

  // 检查文件类型
  const category = getFileCategory(file.name)
  if (!category) {
    fileErrors[file.uid] = '不支持的文件类型'
    return false
  }

  // 检查MIME类型
  if (file.type && !isMimeTypeSupported(file.type)) {
    fileErrors[file.uid] = `不支持的 MIME 类型: ${file.type}`
    return false
  }

  // 检查文件大小
  if ((file.size || 0) > MAX_FILE_SIZE) {
    fileErrors[file.uid] = `文件过大（最大 ${formatFileSize(MAX_FILE_SIZE)}）`
    return false
  }

  // 检查总大小
  if (totalFileSize.value + (file.size || 0) > MAX_TOTAL_FILE_SIZE) {
    fileErrors[file.uid] = `总文件大小超出限制（最大 ${formatFileSize(MAX_TOTAL_FILE_SIZE)}）`
    return false
  }

  // 清除该文件的旧错误
  delete fileErrors[file.uid]
  return true
}

// 处理文件变更
const handleFileChange = (info: UploadChangeParam) => {
  // 过滤掉错误文件（已在上传前校验中处理）
  const validFiles = info.fileList.filter(f => {
    if (!getFileCategory(f.name) || fileErrors[f.uid]) {
      return false
    }
    return true
  })

  // 清理被移除文件的错误信息
  const validUids = new Set(validFiles.map(f => f.uid))
  for (const uid of Object.keys(fileErrors)) {
    if (!validUids.has(uid)) {
      delete fileErrors[uid]
    }
  }

  // 限制文件数量
  if (validFiles.length > MAX_FILE_COUNT) {
    message.warning(`最多只能上传 ${MAX_FILE_COUNT} 个文件`)
    fileList.value = validFiles.slice(0, MAX_FILE_COUNT)
    return
  }

  fileList.value = validFiles
}

// 移除单个文件
const removeFile = (file: UploadFile) => {
  const index = fileList.value.findIndex(f => f.uid === file.uid)
  if (index > -1) {
    fileList.value.splice(index, 1)
  }
  delete fileErrors[file.uid]
}

// 清空所有文件
const clearAllFiles = () => {
  fileList.value = []
  for (const uid of Object.keys(fileErrors)) {
    delete fileErrors[uid]
  }
}

const isCreating = ref(false)
const isCompleted = ref(false)
const isStreaming = ref(false)
const isOutlineStreaming = ref(false)
const currentStep = ref(0)
const taskId = ref('')
const errorVisible = ref(false)
const errorMessage = ref('')
const confirmLoading = ref(false)

// 实时日志
interface RealtimeLog {
  timestamp: number
  level: string
  message: string
}
const realtimeLogs = ref<RealtimeLog[]>([])

// 标题方案
const titleOptions = ref<Array<{mainTitle: string, subTitle: string}>>([])

// 大纲数据
const outline = ref<Array<{section: number, title: string, points: string[]}>>([])

// 大纲数据（流式）
const outlineRaw = ref('')

// 大纲项类型
interface OutlineItem {
  title: string
  points: string[]
  section: number
}

// 解析大纲 JSON（格式为 { "sections": [...] }）
const parsedOutline = computed<OutlineItem[]>(() => {
  if (!outlineRaw.value) return []

  const str = outlineRaw.value.trim()

  // 尝试解析完整的 JSON
  try {
    const parsed = JSON.parse(str)
    if (parsed && Array.isArray(parsed.sections)) {
      return parsed.sections
    }
    return []
  } catch {
    // JSON 不完整时，尝试解析已完成的部分
    try {
      // 找到最后一个完整的 section 对象 }
      // 格式: { "sections": [ {...}, {...} ] }
      const sectionsMatch = str.match(/"sections"\s*:\s*\[/)
      if (!sectionsMatch) return []

      const sectionsStart = str.indexOf('[', sectionsMatch.index)
      if (sectionsStart === -1) return []

      // 从 sections 数组开始，找到最后一个完整的 }
      const afterStart = str.substring(sectionsStart)
      const lastBrace = afterStart.lastIndexOf('}')

      if (lastBrace > 0) {
        const partialArray = afterStart.substring(0, lastBrace + 1) + ']'
        const parsed = JSON.parse(partialArray)
        if (Array.isArray(parsed)) {
          return parsed
        }
      }
      return []
    } catch {
      return []
    }
  }
})

// 内容区域引用（用于自动滚动）
const mainContentRef = ref<HTMLElement | null>(null)

// 配图进度
const imageCount = ref(0)
const totalImages = ref(5)
const imageProgress = ref(0)

// 文章数据
const article = ref<Partial<API.ArticleVO>>({
  mainTitle: '',
  subTitle: '',
  content: '',
  fullContent: '',
  images: [],
})

// === 升级：章节并行状态 ===
const chapterStates = ref<Map<number, ChapterData>>(new Map())
const sortedChapters = computed(() => {
  const chapters = Array.from(chapterStates.value.values())
  return chapters.sort((a, b) => a.section - b.section)
})
const isChapterParallelMode = ref(false)

// 生成统计
interface GenerationStats {
  durationMs: number
  totalPromptTokens: number
  totalCompletionTokens: number
  totalTokens: number
  toolCalls: Array<{agentName: string, toolName: string, timestamp: number}>
}
const generationStats = ref<GenerationStats | null>(null)

// 辅助方法：更新指定章节
const updateChapter = (section: number, updates: Partial<ChapterData>) => {
  const current = chapterStates.value.get(section)
  if (current) {
    chapterStates.value.set(section, { ...current, ...updates })
  }
}

let eventSource: EventSource | null = null

// Markdown 转 HTML
const markdownToHtml = (markdown: string | undefined) => {
  return marked(markdown || '')
}

// 自动滚动到底部
const scrollToBottom = () => {
  nextTick(() => {
    if (mainContentRef.value) {
      mainContentRef.value.scrollTop = mainContentRef.value.scrollHeight
    }
  })
}

// 开始创作
const startCreate = async () => {
  if (!topic.value.trim()) {
    message.warning('请输入选题')
    return
  }

  if (!hasQuota.value) {
    message.warning('配额不足，请先签到')
    checkInStore.openModal()
    return
  }

  isCreating.value = true
  currentStep.value = 0
  realtimeLogs.value = []
  addLog('开始创建文章任务...', 'info')

  try {
    let newTaskId: string | undefined

    // 如果有参考文件，使用 FormData 模式
    if (fileList.value.length > 0) {
      addLog(`正在上传 ${fileList.value.length} 个参考文件...`, 'info')

      const formData = new FormData()
      formData.append('topic', topic.value)
      if (selectedStyle.value) {
        formData.append('style', selectedStyle.value)
      }
      if (selectedImageMethods.value.length > 0) {
        formData.append('enabledImageMethods', JSON.stringify(selectedImageMethods.value))
      }

      // 添加所有参考文件
      for (const file of fileList.value) {
        if (file.originFileObj) {
          formData.append('files', file.originFileObj, file.name)
        }
      }

      const res = await createArticleWithFiles(formData)
      // 拦截后端业务错误（如 50001 配额不足），避免落入 catch 的通用文案
      if (res.data.code !== 0) {
        message.error(res.data.message || '创建文章失败')
        if ((res.data.message || '').includes('配额')) {
          checkInStore.openModal()
        }
        isCreating.value = false
        return
      }
      newTaskId = res.data.data
      addLog('参考文件上传完成', 'success')
    } else {
      // 纯文本模式（向后兼容）
      const res = await createArticle({
        topic: topic.value,
        style: selectedStyle.value || undefined,
        enabledImageMethods: selectedImageMethods.value.length > 0 ? selectedImageMethods.value : undefined
      })
      // 拦截后端业务错误（如 50001 配额不足），避免落入 catch 的通用文案
      if (res.data.code !== 0) {
        message.error(res.data.message || '创建文章失败')
        if ((res.data.message || '').includes('配额')) {
          checkInStore.openModal()
        }
        isCreating.value = false
        return
      }
      newTaskId = res.data.data
    }

    if (!newTaskId) {
      throw new Error('创建任务失败：未返回任务ID')
    }
    taskId.value = newTaskId
    addLog(`任务创建成功，ID: ${newTaskId}`, 'success')

    // 刷新用户信息（更新配额）
    await loginUserStore.fetchLoginUser()

    // 建立 SSE 连接
    addLog('已建立实时连接，开始生成...', 'info')
    eventSource = connectSSE(taskId.value, {
      onMessage: handleSSEMessage,
      onError: handleSSEError,
      onComplete: handleSSEComplete,
    })
  } catch (error) {
    const err = error as Error
    message.error(err.message || '创建任务失败')
    isCreating.value = false
  }
}

// 添加日志
const addLog = (message: string, level: string = 'info') => {
  realtimeLogs.value.push({
    timestamp: Date.now(),
    level,
    message
  })
  // 限制日志数量，最多保留 50 条
  if (realtimeLogs.value.length > 50) {
    realtimeLogs.value.shift()
  }
}

// 格式化日志时间
const formatLogTime = (timestamp: number) => {
  const date = new Date(timestamp)
  return date.toLocaleTimeString('zh-CN', { hour12: false })
}

// 格式化耗时
const formatDuration = (ms: number) => {
  if (ms < 1000) return `${ms}ms`
  const seconds = Math.floor(ms / 1000)
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  const remainSeconds = seconds % 60
  return `${minutes}分${remainSeconds}秒`
}

// 格式化工具调用名称
const formatToolName = (toolName: string) => {
  const map: Record<string, string> = {
    'web_search': '搜索',
    'fact_check': '核查',
    'seo_optimize': 'SEO',
  }
  return map[toolName] || toolName
}

// 处理 SSE 消息
const handleSSEMessage = (msg: SSEMessage) => {
  console.log('SSE消息:', msg)

  switch (msg.type) {
    case 'AGENT1_COMPLETE':
      // 智能体1完成，进入标题生成阶段（显示加载）
      currentPhase.value = 'TITLE_GENERATING'
      currentStep.value = 1
      addLog('智能体1：标题方案生成完成', 'success')
      break

    case 'FILE_PROCESSING':
      // 参考文件处理进度
      addLog(`参考文件处理: ${msg.message || '处理中...'}`, 'info')
      break

    case 'REFERENCE_MATERIALS_READY':
      // 参考素材准备完成
      addLog(`参考素材已就绪（共 ${msg.fileCount || 0} 个文件），已注入生成流程`, 'success')
      break

    case 'TITLES_GENERATED':
      // 标题方案生成完成，切换到选择标题阶段
      currentPhase.value = 'TITLE_SELECTING'
      titleOptions.value = msg.titleOptions || []
      isCreating.value = false
      addLog(`生成了 ${msg.titleOptions?.length || 0} 个标题方案`, 'success')
      break

    case 'AGENT2_STREAMING':
      // 大纲流式输出（显示生成中状态）
      currentPhase.value = 'OUTLINE_GENERATING'
      isOutlineStreaming.value = true
      outlineRaw.value += msg.content || ''
      scrollToBottom()
      break

    case 'OUTLINE_GENERATED':
      // 大纲生成完成，切换到编辑大纲阶段
      currentPhase.value = 'OUTLINE_EDITING'
      outline.value = msg.outline || []
      isCreating.value = false
      isOutlineStreaming.value = false
      addLog('大纲生成完成，等待确认', 'success')
      // 保持在步骤1（规划大纲），用户编辑大纲时仍处于此阶段
      break

    case 'AGENT2_COMPLETE':
      // 大纲完成（内部处理，已在 OUTLINE_GENERATED 中切换阶段）
      // 不改变 currentStep，保持在步骤1，等用户确认大纲后才进入步骤2
      break

    case 'SEARCH_STREAMING':
      // 联网搜索进行中
      currentStep.value = 2
      addLog(msg.message || '正在联网搜索参考素材...', 'info')
      break

    case 'SEARCH_COMPLETE':
      // 联网搜索完成
      addLog(`联网搜索完成，找到 ${msg.resultsCount || 0} 条参考素材`, 'success')
      break

    case 'AGENT3_STREAMING':
      // 正文流式输出，进入步骤3（撰写正文）
      currentPhase.value = 'CONTENT_GENERATING'
      currentStep.value = 3
      isStreaming.value = true
      article.value.content += msg.content || ''
      scrollToBottom()
      break

    case 'AGENT3_COMPLETE':
      // 正文完成，进入配图分析步骤
      isStreaming.value = false
      currentStep.value = 4
      addLog('正文生成完成', 'success')
      break

    case 'AGENT4_COMPLETE':
      // 配图分析完成，进入配图生成步骤
      currentStep.value = 5
      totalImages.value = msg.imageRequirements?.length || 5
      addLog(`配图需求分析完成，共 ${totalImages.value} 张`, 'success')
      break

    case 'IMAGE_COMPLETE':
      // 单张配图完成
      imageCount.value++
      imageProgress.value = Math.round((imageCount.value / totalImages.value) * 100)
      addLog(`配图生成中 ${imageCount.value}/${totalImages.value}`, 'info')
      break

    case 'AGENT5_COMPLETE':
      // 所有配图完成，进入图文合成步骤
      currentStep.value = 6
      article.value.images = msg.images
      addLog('所有配图生成完成', 'success')
      break

    case 'MERGE_COMPLETE':
      // 图文合成完成
      article.value.fullContent = msg.fullContent
      scrollToBottom()
      addLog('图文合成完成', 'success')
      break

    case 'ALL_COMPLETE':
      // 全部完成
      currentPhase.value = 'COMPLETED'
      currentStep.value = 7
      isCompleted.value = true
      generationStats.value = msg.stats || null
      if (msg.stats) {
        const toolNames = (msg.stats.toolCalls || []).map((t: any) => t.toolName).join(', ')
        addLog(`✨ 文章创作完成！耗时 ${formatDuration(msg.stats.durationMs)}，消耗 ${msg.stats.totalTokens} tokens${toolNames ? '，工具: ' + toolNames : ''}`, 'success')
      } else {
        addLog('✨ 文章创作完成！', 'success')
      }
      message.success('文章创作完成!')
      break

    case 'ERROR':
      errorMessage.value = msg.message || '创作失败'
      errorVisible.value = true
      isCreating.value = false
      currentPhase.value = 'INPUT'
      addLog(`创作失败: ${msg.message || '未知错误'}`, 'error')
      break

    // === 升级：章节级并行 SSE 消息处理 ===
    case 'CHAPTER_PHASE_START':
      isChapterParallelMode.value = true
      currentPhase.value = 'CONTENT_GENERATING'
      currentStep.value = 2
      chapterStates.value = new Map()
      if (msg.sections) {
        msg.sections.forEach((s: any) => {
          chapterStates.value.set(s.section, {
            section: s.section,
            title: s.title,
            content: '',
            status: 'pending',
            images: [],
            imageRequirements: [],
          })
        })
      }
      addLog(`章节并行生成开始，共 ${msg.totalChapters} 个章节`, 'info')
      break

    case 'CHAPTER_START':
      updateChapter(msg.section, { status: 'generating' })
      addLog(`章节 ${msg.section}「${msg.sectionTitle}」开始生成`, 'info')
      break

    case 'CHAPTER_STREAMING':
      // 章节正文流式输出
      const chState = chapterStates.value.get(msg.section)
      if (chState) {
        chState.content += msg.content || ''
        // 同时追加到 article.content 保持整体渲染
        article.value.content += msg.content || ''
      }
      scrollToBottom()
      break

    case 'CHAPTER_CONTENT_DONE':
      // 某章节正文完成
      updateChapter(msg.section, { status: 'content_done', content: msg.content })
      addLog(`章节 ${msg.section}「${msg.sectionTitle}」正文完成`, 'success')
      break

    case 'CHAPTER_IMAGE_ANALYSIS':
      // 某章节配图需求分析完成
      updateChapter(msg.section, {
        status: 'content_done',
        imageRequirements: msg.imageRequirements || [],
      })
      addLog(`章节 ${msg.section} 配图需求分析完成`, 'info')
      break

    case 'CHAPTER_IMAGE_GENERATING':
      // 某章节开始生成配图
      addLog(`章节 ${msg.section} 开始生成 ${msg.imageCount} 张配图`, 'info')
      break

    case 'IMAGE_COMPLETE':
      // 单张配图完成（带 section 字段）
      if (msg.section) {
        const ch2 = chapterStates.value.get(msg.section)
        if (ch2 && msg.image) {
          ch2.images.push(msg.image)
        }
      }
      imageCount.value++
      imageProgress.value = Math.round((imageCount.value / totalImages.value) * 100)
      break

    case 'ALL_CHAPTERS_DONE':
      // 所有章节完成
      currentStep.value = 3
      addLog('所有章节并行生成完成，开始图文合成', 'success')
      break
  }
}

// 确认标题
const handleConfirmTitle = async (data: {mainTitle: string, subTitle: string, userDescription: string}) => {
  confirmLoading.value = true
  try {
    await confirmTitle({
      taskId: taskId.value,
      selectedMainTitle: data.mainTitle,
      selectedSubTitle: data.subTitle,
      userDescription: data.userDescription
    })
    // 保存标题信息，用于大纲生成阶段展示
    article.value.mainTitle = data.mainTitle
    article.value.subTitle = data.subTitle
    // 不直接切换阶段，等待 SSE 消息 OUTLINE_GENERATED
    message.success('标题已确认，正在生成大纲...')
  } catch (error) {
    const err = error as Error
    message.error(err.message || '确认标题失败')
  } finally {
    confirmLoading.value = false
  }
}

// 确认大纲
const handleConfirmOutline = async (outlineData: Array<{section: number, title: string, points: string[]}>) => {
  confirmLoading.value = true
  try {
    await confirmOutline({
      taskId: taskId.value,
      outline: outlineData
    })
    // 更新 outlineRaw 为用户修改后的大纲，确保 CONTENT_GENERATING 阶段展示正确的大纲
    outlineRaw.value = JSON.stringify({ sections: outlineData })
    // 不直接切换阶段，等待后端开始生成正文并推送 AGENT3_STREAMING
    message.success('大纲已确认，正在生成正文...')
  } catch (error) {
    const err = error as Error
    message.error(err.message || '确认大纲失败')
  } finally {
    confirmLoading.value = false
  }
}

// 处理 SSE 错误
const handleSSEError = (error: Event) => {
  console.error('SSE错误:', error)
  message.error('连接失败,请重试')
  isCreating.value = false
}

// 处理 SSE 完成
const handleSSEComplete = () => {
  console.log('SSE连接关闭')
}

// 复制全文
const copyContent = async () => {
  const content = article.value.fullContent || article.value.content || ''
  try {
    await navigator.clipboard.writeText(content)
    message.success('已复制到剪贴板')
  } catch {
    message.error('复制失败')
  }
}

// 查看文章详情
const viewArticle = () => {
  router.push(`/article/${taskId.value}`)
}

// 重新创作
const resetCreate = () => {
  currentPhase.value = 'INPUT'
  topic.value = ''
  selectedStyle.value = ''
  selectedImageMethods.value = []
  titleOptions.value = []
  outline.value = []
  isCreating.value = false
  isCompleted.value = false
  isStreaming.value = false
  isOutlineStreaming.value = false
  currentStep.value = 0
  imageCount.value = 0
  imageProgress.value = 0
  outlineRaw.value = ''
  confirmLoading.value = false
  realtimeLogs.value = []
  chapterStates.value = new Map()
  isChapterParallelMode.value = false
  generationStats.value = null
  fileList.value = []
  for (const uid of Object.keys(fileErrors)) {
    delete fileErrors[uid]
  }
  article.value = {
    mainTitle: '',
    subTitle: '',
    content: '',
    fullContent: '',
    images: [],
  }
}

// 组件挂载时检查路由参数
onMounted(() => {
  if (route.query.topic) {
    topic.value = route.query.topic as string
  }
})

// 组件卸载前关闭 SSE
onBeforeUnmount(() => {
  closeSSE(eventSource)
})
</script>

<style scoped lang="scss">
.article-create-page {
  height: calc(100vh - 64px);
  background: var(--color-background-secondary);
  overflow: hidden;
}

.create-layout {
  display: grid;
  grid-template-columns: 320px 1fr 300px;
  height: 100%;
}

/* 左侧边栏 */
.sidebar-left {
  background: white;
  border-right: 1px solid var(--color-border);
  padding: 24px;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
}

.sidebar-header {
  margin-bottom: 24px;
  padding-bottom: 20px;
  border-bottom: 1px solid var(--color-border-light);
}

.sidebar-title {
  font-size: 18px;
  font-weight: 700;
  margin: 0 0 4px;
  color: var(--color-text);
}

.sidebar-subtitle {
  font-size: 13px;
  color: var(--color-text-muted);
  margin: 0;
}

.flow-timeline {
  flex: 1;
}

.flow-item {
  display: flex;
  gap: 14px;
  padding: 14px 0;
  position: relative;

  &:not(:last-child)::before {
    content: '';
    position: absolute;
    left: 15px;
    top: 46px;
    bottom: -14px;
    width: 2px;
    background: var(--color-border);
  }

  &.completed::before {
    background: var(--color-primary);
  }

  &.active::before {
    background: linear-gradient(180deg, var(--color-primary) 50%, var(--color-border) 50%);
  }
}

.flow-indicator {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  font-size: 14px;
  transition: all var(--transition-normal);

  .pending & {
    background: var(--color-background-tertiary);
    color: var(--color-text-muted);
    border: 2px solid var(--color-border);
  }

  .active & {
    background: rgba(34, 197, 94, 0.1);
    color: var(--color-primary);
    border: 2px solid var(--color-primary);
  }

  .completed & {
    background: var(--color-primary);
    color: white;
  }

  .step-number {
    font-weight: 600;
  }

  .spin-icon {
    animation: spin 1s linear infinite;
  }
}

.flow-content {
  flex: 1;
  min-width: 0;
}

.flow-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--color-text);
  margin-bottom: 2px;

  .pending & {
    color: var(--color-text-muted);
  }

  .active & {
    color: var(--color-primary-dark);
  }
}

.flow-desc {
  font-size: 12px;
  color: var(--color-text-muted);
  line-height: 1.4;
}

.flow-status {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 6px;
  font-size: 12px;
  color: var(--color-primary);
  font-weight: 500;
}

.status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--color-primary);
  animation: pulse 1.5s infinite;
}


/* 主内容区 */
.main-content {
  padding: 32px 40px;
  overflow-y: auto;
  background: white;
}

/* 输入状态 */
.input-state {
  max-width: 700px;
  margin: 0 auto;
  padding-top: 60px;
}

.input-card {
  background: var(--color-background-secondary);
  border-radius: var(--radius-xl);
  padding: 40px;
}

.input-header {
  text-align: center;
  margin-bottom: 32px;
}

.input-title {
  font-size: 28px;
  font-weight: 700;
  margin: 0 0 8px;
  color: var(--color-text);
}

.input-subtitle {
  font-size: 15px;
  color: var(--color-text-secondary);
  margin: 0;
}

.input-area {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.topic-textarea {
  font-size: 15px;
  border-radius: var(--radius-lg);
  padding: 16px;
  background: white;

  &:focus {
    border-color: var(--color-primary);
    box-shadow: 0 0 0 3px rgba(34, 197, 94, 0.1);
  }
}

.create-btn.ant-btn {
  height: 52px;
  font-size: 16px;
  font-weight: 600;
  border-radius: var(--radius-lg);
  background: var(--gradient-primary) !important;
  border: none !important;
  color: white !important;
  box-shadow: 0 4px 14px rgba(34, 197, 94, 0.3) !important;

  &:hover,
  &:focus,
  &:active {
    background: var(--gradient-primary) !important;
    color: white !important;
    border: none !important;
    box-shadow: 0 4px 14px rgba(34, 197, 94, 0.3) !important;
    opacity: 0.92;
  }

  &:disabled,
  &.ant-btn-disabled {
    background: var(--color-border) !important;
    box-shadow: none !important;
    opacity: 0.6;
    color: var(--color-text-muted) !important;
  }
}

.quota-warning {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  margin-top: 12px;
  padding: 10px 16px;
  background: rgba(255, 77, 79, 0.08);
  border: 1px solid rgba(255, 77, 79, 0.2);
  border-radius: var(--radius-md);
  color: #ff4d4f;
  font-size: 13px;
}

/* 警告区"去签到"链接（跟随警告配色） */
.quota-checkin-btn {
  padding: 0;
  height: auto;
  color: #ff4d4f;
  font-weight: 600;
  text-decoration: underline;
}

.quota-checkin-btn:hover {
  color: #ff7875;
}

/* 文章风格选择 */
.style-section {
  padding: 16px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-lg);
  border: 1px solid var(--color-border-light);
}

.style-group {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}

.style-group :deep(.ant-radio-wrapper) {
  margin: 0;
  padding: 6px 12px;
  background: white;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  transition: all 0.2s;
}

.style-group :deep(.ant-radio-wrapper:hover) {
  border-color: var(--color-primary);
  background: rgba(34, 197, 94, 0.04);
}

.style-group :deep(.ant-radio-wrapper-checked) {
  border-color: var(--color-primary);
  background: rgba(34, 197, 94, 0.08);
}

/* 配图方式选择 */
.image-methods-section {
  padding: 16px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-lg);
  border: 1px solid var(--color-border-light);
}

.section-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}

.section-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--color-text);
}

.section-tip {
  font-size: 12px;
  color: var(--color-text-muted);
}

.methods-group {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}

.methods-group :deep(.ant-checkbox-wrapper) {
  margin: 0;
  padding: 6px 12px;
  background: white;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  transition: all 0.2s;
}

.methods-group :deep(.ant-checkbox-wrapper:hover) {
  border-color: var(--color-primary);
  background: rgba(34, 197, 94, 0.04);
}

.methods-group :deep(.ant-checkbox-wrapper-checked) {
  border-color: var(--color-primary);
  background: rgba(34, 197, 94, 0.08);
}

.methods-group :deep(.ant-checkbox-wrapper-disabled) {
  opacity: 0.6;
  cursor: not-allowed;
}

.vip-icon {
  color: var(--color-primary);
  font-size: 12px;
  margin-left: 4px;
}

.vip-notice {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 12px;
  padding: 10px 14px;
  background: rgba(34, 197, 94, 0.08);
  border-radius: var(--radius-md);
  font-size: 12px;
  color: var(--color-primary-dark);
  border: 1px solid rgba(34, 197, 94, 0.2);

  .anticon {
    color: var(--color-primary);
  }

  .upgrade-link {
    color: var(--color-primary);
    font-weight: 600;
    text-decoration: none;

    &:hover {
      text-decoration: underline;
    }
  }
}

/* === 参考文件上传样式 === */
.file-upload-section {
  padding: 16px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-lg);
  border: 1px solid var(--color-border-light);
}

.file-dragger {
  :deep(.ant-upload-drag) {
    border: 2px dashed var(--color-border);
    border-radius: var(--radius-lg);
    background: white;
    transition: all var(--transition-normal);

    &:hover {
      border-color: var(--color-primary);
      background: rgba(34, 197, 94, 0.02);
    }
  }
}

.dragger-content {
  padding: 16px 0;
}

.dragger-icon {
  font-size: 36px;
  color: var(--color-primary);
  margin-bottom: 8px;
}

.dragger-text {
  font-size: 14px;
  color: var(--color-text);
  margin: 0 0 4px;
  font-weight: 500;
}

.dragger-hint {
  font-size: 12px;
  color: var(--color-text-muted);
  margin: 0;
  line-height: 1.6;
}

/* 已选文件列表 */
.file-list {
  margin-top: 12px;
  background: white;
  border-radius: var(--radius-md);
  border: 1px solid var(--color-border-light);
  overflow: hidden;
}

.file-list-header {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 14px;
  background: var(--color-background-secondary);
  border-bottom: 1px solid var(--color-border-light);
}

.file-count {
  font-size: 12px;
  font-weight: 600;
  color: var(--color-text);
}

.file-total-size {
  font-size: 12px;
  color: var(--color-text-muted);
}

.file-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  border-bottom: 1px solid var(--color-border-light);
  transition: background var(--transition-fast);

  &:last-child {
    border-bottom: none;
  }

  &:hover {
    background: var(--color-background-secondary);
  }

  &.file-error {
    background: rgba(255, 77, 79, 0.04);
  }
}

.file-item-info {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: 1;
  min-width: 0;
}

.file-type-badge {
  flex-shrink: 0;
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: 11px;
  font-weight: 600;
  color: white;

  &.image {
    background: #3B82F6;
  }

  &.document {
    background: #22C55E;
  }

  &.table {
    background: #F59E0B;
  }
}

.file-name {
  flex: 1;
  font-size: 13px;
  color: var(--color-text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.file-size {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--color-text-muted);
}

.file-item-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
  margin-left: 8px;
}

.file-error-tag {
  font-size: 11px;
}

/* 创作进行中 */
.creating-state,
.completed-state {
  max-width: 100%;
}

/* 标题区域 */
.preview-header {
  text-align: center;
  margin-bottom: 24px;
  padding-bottom: 24px;
  border-bottom: 1px solid var(--color-border-light);
}

.article-title {
  font-size: 28px;
  font-weight: 700;
  margin: 0 0 8px;
  color: var(--color-text);
  line-height: 1.4;
}

.article-subtitle {
  font-size: 16px;
  color: var(--color-text-secondary);
  margin: 0;
}

/* 大纲预览 */
.outline-preview {
  margin-bottom: 24px;
  padding: 20px 24px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-lg);
}

.section-label {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  font-weight: 600;
  color: var(--color-primary);
  margin-bottom: 16px;
}

.outline-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.outline-item {
  padding: 12px 16px;
  background: white;
  border-radius: var(--radius-md);
  border-left: 3px solid var(--color-primary);
}

.outline-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--color-text);
  margin-bottom: 8px;
}

.outline-points {
  margin: 0;
  padding-left: 18px;

  li {
    font-size: 13px;
    color: var(--color-text-secondary);
    line-height: 1.6;
    margin-bottom: 4px;

    &:last-child {
      margin-bottom: 0;
    }
  }
}

/* 正文预览 */
.content-preview {
  line-height: 1.8;
}

.markdown-body {
  line-height: 1.8;
  font-size: 15px;
  color: var(--color-text);

  :deep(h2) {
    font-size: 20px;
    font-weight: 600;
    margin: 24px 0 14px;
    padding-bottom: 10px;
    border-bottom: 1px solid var(--color-border);
    color: var(--color-text);
  }

  :deep(p) {
    margin-bottom: 14px;
    text-indent: 2em;
  }

  :deep(img) {
    display: block;
    max-width: 100%;
    max-height: 600px;
    width: auto;
    height: auto;
    margin: 20px auto;
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-md);
    object-fit: contain;
  }

  // Mermaid 图表特殊处理（SVG 格式）
  :deep(img[src$=".svg"]) {
    max-width: 800px;
    max-height: 500px;
  }
}

.typing-cursor {
  display: inline-block;
  animation: blink 1s infinite;
  color: var(--color-primary);
  font-weight: bold;
  font-size: 18px;
}

/* 章节卡片容器 */
.chapters-container {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.image-progress-box {
  background: var(--color-background-secondary);
  border-radius: var(--radius-lg);
  padding: 24px;
  margin-top: 24px;
  text-align: center;

  .progress-header {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    margin-bottom: 16px;
    font-size: 15px;
    font-weight: 600;
    color: var(--color-text);
  }

  .progress-hint {
    margin: 12px 0 0;
    font-size: 13px;
    color: var(--color-text-muted);
  }
}

.loading-placeholder {
  text-align: center;
  padding: 100px 0;

  p {
    margin: 16px 0 0;
    color: var(--color-text-secondary);
    font-size: 15px;
  }
}

/* 完成状态 */
.success-header {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 10px 20px;
  background: var(--gradient-primary);
  border-radius: var(--radius-full);
  margin-bottom: 24px;
  color: white;
  font-size: 14px;
  font-weight: 600;

  .success-icon {
    font-size: 16px;
  }
}

/* 生成统计横幅 */
.stats-banner {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  padding: 16px 20px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-lg);
  border: 1px solid var(--color-border-light);
  margin-bottom: 24px;
}

.stats-banner-item {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  color: var(--color-text-secondary);

  .anticon {
    color: var(--color-primary);
    font-size: 14px;
  }
}

.stats-banner-label {
  font-weight: 500;
  color: var(--color-text-muted);
}

.stats-banner-value {
  font-weight: 600;
  color: var(--color-text);
  margin-left: 2px;
}

/* 工具调用明细 */
.tool-calls-list {
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid var(--color-border-light);
}

.tool-calls-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--color-text-muted);
  margin-bottom: 8px;
}

.tool-call-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  background: var(--color-background);
  border-radius: var(--radius-sm);
  margin-bottom: 4px;
  font-size: 12px;
}

.tool-call-name {
  font-weight: 600;
  color: var(--color-primary);
}

.tool-call-agent {
  color: var(--color-text-muted);
  font-size: 11px;
  font-family: monospace;
}

/* 右侧辅助面板 */
.sidebar-right {
  background: white;
  border-left: 1px solid var(--color-border);
  padding: 24px;
  display: flex;
  flex-direction: column;
  gap: 20px;
  overflow-y: auto;
}

.panel-section {
  padding-bottom: 20px;
  border-bottom: 1px solid var(--color-border-light);

  &:last-of-type {
    border-bottom: none;
    padding-bottom: 0;
  }
}

.panel-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  font-weight: 600;
  color: var(--color-text);
  margin: 0 0 16px;
}

/* 配额信息样式 */
.quota-section {
  background: linear-gradient(135deg, rgba(34, 197, 94, 0.05) 0%, rgba(34, 197, 94, 0.02) 100%);
  border-radius: var(--radius-lg);
  padding: 16px !important;
  margin: -8px -8px 12px -8px;
}

.quota-admin {
  display: flex;
  align-items: center;
  gap: 10px;
}

.quota-badge {
  padding: 4px 10px;
  border-radius: var(--radius-full);
  font-size: 12px;
  font-weight: 600;

  &.admin {
    background: linear-gradient(135deg, #0F172A 0%, #1E293B 100%);
    color: white;
  }

  &.vip {
    background: var(--gradient-primary);
    color: white;
  }
}

.quota-text {
  font-size: 14px;
  color: var(--color-text-secondary);
}

.quota-info {
  text-align: center;
}

.quota-display {
  display: flex;
  align-items: baseline;
  justify-content: center;
  gap: 4px;
}

.quota-number {
  font-size: 36px;
  font-weight: 700;
  color: var(--color-primary);
  line-height: 1;

  &.low {
    color: #faad14;
  }

  &.empty {
    color: #ff4d4f;
  }
}

.quota-unit {
  font-size: 14px;
  color: var(--color-text-muted);
}

.quota-label {
  font-size: 12px;
  color: var(--color-text-muted);
  margin: 4px 0 12px;
}

.quota-progress {
  max-width: 120px;
  margin: 0 auto;
}

/* 热门选题 */
.hot-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.hot-tag {
  display: inline-block;
  padding: 8px 12px;
  background: var(--color-background-secondary);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  font-size: 12px;
  color: var(--color-text-secondary);
  cursor: pointer;
  transition: all var(--transition-fast);

  &:hover {
    border-color: var(--color-primary);
    color: var(--color-primary);
    background: rgba(34, 197, 94, 0.05);
    transform: translateY(-1px);
  }
}

/* 创作技巧 */
.tips-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.tip-item {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 12px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-md);
  transition: all var(--transition-fast);

  &:hover {
    background: rgba(34, 197, 94, 0.05);
  }
}

.tip-icon {
  width: 24px;
  height: 24px;
  border-radius: 50%;
  background: var(--gradient-primary);
  color: white;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  font-weight: 600;
  flex-shrink: 0;
}

.tip-content {
  flex: 1;
  min-width: 0;
}

.tip-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--color-text);
  margin-bottom: 2px;
}

.tip-desc {
  font-size: 11px;
  color: var(--color-text-muted);
  line-height: 1.4;
}

/* 创作进度信息 */
.progress-info {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 16px;
}

.progress-step {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 10px 12px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-md);
}

.step-label {
  font-size: 12px;
  color: var(--color-text-muted);
}

.step-value {
  font-size: 13px;
  font-weight: 600;
  color: var(--color-primary);
}

.progress-tip {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 12px;
  background: rgba(34, 197, 94, 0.08);
  border-radius: var(--radius-md);
  font-size: 12px;
  color: var(--color-primary-dark);
  line-height: 1.5;

  .anticon {
    flex-shrink: 0;
    margin-top: 2px;
  }

  &.waiting {
    background: rgba(250, 173, 20, 0.08);
    color: #d48806;
  }
}

/* 实时日志 */
.realtime-logs-section {
  .logs-container {
    max-height: 300px;
    overflow-y: auto;
    background: var(--color-background);
    border-radius: var(--radius-md);
    border: 1px solid var(--color-border-light);
    padding: 8px;

    .log-entry {
      display: flex;
      gap: 8px;
      padding: 6px 8px;
      font-size: 11px;
      line-height: 1.4;
      border-radius: var(--radius-sm);
      margin-bottom: 4px;
      transition: background var(--transition-fast);

      &:hover {
        background: var(--color-background-secondary);
      }

      &.success {
        .log-time {
          color: var(--color-success);
        }
      }

      &.error {
        background: rgba(239, 68, 68, 0.05);
        .log-time {
          color: var(--color-error);
        }
        .log-message {
          color: var(--color-error);
        }
      }

      .log-time {
        flex-shrink: 0;
        color: var(--color-text-muted);
        font-weight: 500;
      }

      .log-message {
        flex: 1;
        color: var(--color-text-secondary);
      }
    }

    &::-webkit-scrollbar {
      width: 6px;
    }

    &::-webkit-scrollbar-thumb {
      background: var(--color-border);
      border-radius: var(--radius-full);
    }

    &::-webkit-scrollbar-track {
      background: transparent;
    }
  }
}

/* 选题展示 */
.topic-display {
  padding: 12px 16px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-md);
  border-left: 3px solid var(--color-primary);

  p {
    margin: 0;
    font-size: 13px;
    color: var(--color-text);
    line-height: 1.6;
  }
}

/* 提示面板样式 */
.tips-section {
  .tip-icon {
    background: transparent;
    font-size: 16px;
  }

  .tip-desc {
    font-size: 12px;
  }
}

/* 文章统计 */
.stats-section {
  margin-top: auto;
}

.stats-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.stat-item {
  text-align: center;
  padding: 16px 12px;
  background: var(--color-background-secondary);
  border-radius: var(--radius-md);
}

.stat-value {
  font-size: 24px;
  font-weight: 700;
  color: var(--color-primary);
  margin-bottom: 4px;
}

.stat-label {
  font-size: 12px;
  color: var(--color-text-muted);
}

/* 底部帮助链接 */
.panel-footer {
  margin-top: auto;
  padding-top: 16px;
  border-top: 1px solid var(--color-border-light);
  display: flex;
  justify-content: center;
  gap: 20px;
}

.help-link {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--color-text-muted);
  cursor: pointer;
  transition: color var(--transition-fast);

  &:hover {
    color: var(--color-primary);
  }
}

.action-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.action-btn {
  height: 40px;
  font-size: 13px;
  font-weight: 500;
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;

  &.primary {
    background: var(--gradient-primary);
    border: none;
    color: white;

    &:hover {
      opacity: 0.9;
    }
  }
}

/* 阶段切换过渡动画 */
.fade-slide-enter-active,
.fade-slide-leave-active {
  transition: all 0.3s ease;
}

.fade-slide-enter-from {
  opacity: 0;
  transform: translateX(30px);
}

.fade-slide-leave-to {
  opacity: 0;
  transform: translateX(-30px);
}

/* 动画 */
@keyframes blink {
  0%, 50% { opacity: 1; }
  51%, 100% { opacity: 0; }
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.5; }
}

/* 加载阶段样式 */
.loading-stage {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 120px 40px;
  text-align: center;

  h3 {
    font-size: 20px;
    font-weight: 600;
    color: var(--color-text);
    margin: 24px 0 8px;
  }

  p {
    font-size: 14px;
    color: var(--color-text-secondary);
    margin: 0;
  }
}

/* 大纲生成中状态 */
.outline-generating-state {
  max-width: 100%;
}

.outline-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 40px 20px;
  font-size: 14px;
  color: var(--color-text-secondary);
}

/* 渐入动画 */
@keyframes fade-in {
  from {
    opacity: 0;
    transform: translateY(-10px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

.fade-in {
  animation: fade-in 0.4s ease-out;
}

/* 响应式 */
@media (max-width: 1400px) {
  .create-layout {
    grid-template-columns: 280px 1fr 260px;
  }
}

@media (max-width: 1200px) {
  .create-layout {
    grid-template-columns: 240px 1fr 220px;
  }
}

@media (max-width: 992px) {
  .article-create-page {
    height: auto;
    min-height: calc(100vh - 64px);
    overflow: visible;
  }

  .create-layout {
    grid-template-columns: 1fr;
    height: auto;
  }

  .sidebar-left,
  .sidebar-right {
    display: none;
  }

  .main-content {
    padding: 20px;
  }
}
</style>
