<template>
  <a-drawer
    :open="notificationStore.visible"
    placement="right"
    :width="380"
    :closable="true"
    title="通知中心"
    class="notification-drawer"
    @close="notificationStore.closeDrawer()"
  >
    <div class="notification-toolbar">
      <span class="toolbar-hint">
        {{ notificationStore.unreadCount > 0 ? `${notificationStore.unreadCount} 条未读` : '暂无未读通知' }}
      </span>
      <a-button
        v-if="notificationStore.unreadCount > 0"
        type="link"
        size="small"
        @click="notificationStore.markAllRead()"
      >
        全部已读
      </a-button>
    </div>

    <a-spin :spinning="notificationStore.loading">
      <a-empty v-if="notificationStore.list.length === 0" description="暂无通知" />
      <div v-else class="notification-list">
        <div
          v-for="n in notificationStore.list"
          :key="n.id"
          :class="['notification-item', { unread: !n.isRead, clickable: n.taskId }]"
          @click="handleClick(n)"
        >
          <component :is="typeIcon(n.type)" class="item-icon" :class="n.type" />
          <div class="item-body">
            <div class="item-title">{{ n.title }}</div>
            <div class="item-content">{{ n.content }}</div>
            <div class="item-time">{{ formatTime(n.createTime) }}</div>
          </div>
          <span v-if="!n.isRead" class="unread-dot" />
        </div>
      </div>
    </a-spin>
  </a-drawer>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router'
import {
  CheckCircleFilled,
  CloseCircleFilled,
  CrownFilled,
  CalendarFilled,
  BellOutlined,
  WarningFilled,
} from '@ant-design/icons-vue'
import { useNotificationStore } from '@/stores/notification.ts'

const notificationStore = useNotificationStore()
const router = useRouter()

/** 按通知类型映射图标（完成绿勾 / 失败红叉 / 支付皇冠 / 签到日历 / 配额告警） */
function typeIcon(type?: string) {
  switch (type) {
    case 'task.completed':
      return CheckCircleFilled
    case 'task.failed':
      return CloseCircleFilled
    case 'payment.succeeded':
      return CrownFilled
    case 'checkin.created':
      return CalendarFilled
    case 'quota.exhausted':
      return WarningFilled
    default:
      return BellOutlined
  }
}

/** 点击通知：标记已读 + 关联任务则跳转文章详情 */
async function handleClick(n: API.NotificationVO) {
  if (!n.isRead) {
    await notificationStore.markRead(n)
  }
  if (n.taskId) {
    await router.push(`/article/${n.taskId}`)
  }
}

/** 时间格式化（后端 time.Time → "2026-08-13 10:30"） */
function formatTime(t?: string) {
  if (!t) {
    return ''
  }
  const d = new Date(t)
  if (isNaN(d.getTime())) {
    return ''
  }
  const pad = (x: number) => String(x).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}
</script>

<style scoped>
.notification-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.toolbar-hint {
  font-size: 13px;
  color: var(--color-text-secondary);
}

.notification-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.notification-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px;
  border-radius: var(--radius-md);
  background: var(--color-background-secondary);
  border: 1px solid var(--color-border);
  transition: all var(--transition-fast);
  position: relative;
}

.notification-item.clickable {
  cursor: pointer;
}

.notification-item.clickable:hover {
  border-color: var(--color-primary);
  background: rgba(34, 197, 94, 0.06);
}

.notification-item.unread {
  background: rgba(34, 197, 94, 0.04);
}

.item-icon {
  font-size: 18px;
  margin-top: 2px;
  flex-shrink: 0;
}

.item-icon.task\.completed {
  color: var(--color-primary);
}

.item-icon.task\.failed {
  color: #ff4d4f;
}

.item-icon.payment\.succeeded {
  color: #faad14;
}

.item-icon.checkin\.created {
  color: #1677ff;
}

.item-icon.quota\.exhausted {
  color: #fa8c16;
}

.item-body {
  flex: 1;
  min-width: 0;
}

.item-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--color-text);
}

.item-content {
  margin-top: 2px;
  font-size: 13px;
  color: var(--color-text-secondary);
  line-height: 1.5;
  word-break: break-all;
}

.item-time {
  margin-top: 4px;
  font-size: 12px;
  color: var(--color-text-secondary);
  opacity: 0.7;
}

.unread-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #ff4d4f;
  flex-shrink: 0;
  margin-top: 6px;
}
</style>
