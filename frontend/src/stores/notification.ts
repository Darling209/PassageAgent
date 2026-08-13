import { defineStore } from 'pinia'
import { ref } from 'vue'
import {
  listNotifications,
  getUnreadCount,
  markNotificationRead,
  markAllNotificationsRead,
} from '@/api/notificationController.ts'
import { API_BASE_URL } from '@/config/env'

/** 重连退避：1s 起倍增，30s 封顶；连接成功后重置 */
const INITIAL_RETRY_DELAY = 1_000
const MAX_RETRY_DELAY = 30_000
/** 抽屉列表最多缓存条数（超出的通知经 REST 拉取回溯） */
const MAX_LIST_SIZE = 50

/**
 * 站内通知中心（顶栏铃铛 + 通知抽屉 + WS 实时推送）
 * 实时通道：WS /api/ws/notify，断线自动指数退避重连；登出主动断开
 */
export const useNotificationStore = defineStore('notification', () => {
  // 未读红点数
  const unreadCount = ref(0)
  // 通知列表（抽屉内展示）
  const list = ref<API.NotificationVO[]>([])
  // 抽屉开关
  const visible = ref(false)
  // 列表加载中
  const loading = ref(false)

  // ---- WebSocket 连接（单例：模块内变量，随 store 生命周期，不在 state 中） ----
  let ws: WebSocket | null = null
  let retryDelay = INITIAL_RETRY_DELAY
  let retryTimer: ReturnType<typeof setTimeout> | null = null
  // 主动断开标记（登出置 true，onclose 不再重连）
  let manuallyClosed = false

  /** 建立 WS 连接（幂等：已连接/连接中直接返回） */
  function connect() {
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) {
      return
    }
    manuallyClosed = false
    try {
      const wsUrl = API_BASE_URL.replace(/^http/, 'ws') + '/ws/notify'
      ws = new WebSocket(wsUrl)
    } catch {
      // URL 非法等异常按断开处理，走退避重连
      scheduleReconnect()
      return
    }

    ws.onopen = () => {
      retryDelay = INITIAL_RETRY_DELAY
      console.log('[通知] WS 已连接')
    }

    ws.onmessage = (event) => {
      let msg: { type?: string; data?: API.NotificationVO }
      try {
        msg = JSON.parse(event.data)
      } catch {
        return
      }
      if (msg.type !== 'notification' || !msg.data) {
        return
      }
      // 实时通知：插入列表头部 + 未读数 +1（后端只对新落库通知推送，isRead 恒为 0）
      list.value.unshift(msg.data)
      if (list.value.length > MAX_LIST_SIZE) {
        list.value.pop()
      }
      unreadCount.value += 1
    }

    ws.onclose = () => {
      ws = null
      if (!manuallyClosed) {
        console.log(`[通知] WS 断开，${retryDelay / 1000}s 后重连`)
        scheduleReconnect()
      } else {
        console.log('[通知] WS 已主动断开（登出）')
      }
    }

    ws.onerror = () => {
      // 出错后浏览器会继续触发 onclose，重连逻辑统一在 onclose 处理
      ws?.close()
    }
  }

  /** 断线退避重连（1s → 2s → 4s … → 30s 封顶） */
  function scheduleReconnect() {
    if (retryTimer) {
      return
    }
    retryTimer = setTimeout(() => {
      retryTimer = null
      connect()
      retryDelay = Math.min(retryDelay * 2, MAX_RETRY_DELAY)
    }, retryDelay)
  }

  /** 主动断开（登出时调用：停止重连并清理） */
  function disconnect() {
    manuallyClosed = true
    if (retryTimer) {
      clearTimeout(retryTimer)
      retryTimer = null
    }
    if (ws) {
      ws.close()
      ws = null
    }
    retryDelay = INITIAL_RETRY_DELAY
  }

  /** 拉取未读数（登录后 / 抽屉关闭时同步） */
  async function fetchUnread() {
    const res = await getUnreadCount()
    if (res.data.code === 0 && res.data.data) {
      unreadCount.value = res.data.data.count ?? 0
    }
  }

  /** 拉取通知列表（当前仅取第一页） */
  async function fetchList() {
    loading.value = true
    try {
      const res = await listNotifications({ pageNum: 1, pageSize: 10 })
      if (res.data.code === 0 && res.data.data) {
        list.value = res.data.data.records ?? []
      }
    } finally {
      loading.value = false
    }
  }

  /** 打开抽屉（同时刷新列表） */
  function openDrawer() {
    visible.value = true
    fetchList()
  }

  /** 关闭抽屉（同步一次未读数，兜底 WS 断开期间错过的通知） */
  function closeDrawer() {
    visible.value = false
    fetchUnread()
  }

  /** 标记单条已读（已读跳过；成功后本地同步红点） */
  async function markRead(n: API.NotificationVO) {
    if (!n.id || n.isRead) {
      return
    }
    const res = await markNotificationRead([n.id])
    if (res.data.code === 0) {
      n.isRead = 1
      unreadCount.value = Math.max(0, unreadCount.value - 1)
    }
  }

  /** 全部标记已读 */
  async function markAllRead() {
    if (unreadCount.value === 0) {
      return
    }
    const res = await markAllNotificationsRead()
    if (res.data.code === 0) {
      list.value.forEach((n) => (n.isRead = 1))
      unreadCount.value = 0
    }
  }

  /** 登出清空本地状态 */
  function reset() {
    list.value = []
    unreadCount.value = 0
  }

  return {
    unreadCount,
    list,
    visible,
    loading,
    connect,
    disconnect,
    fetchUnread,
    fetchList,
    openDrawer,
    closeDrawer,
    markRead,
    markAllRead,
    reset,
  }
})
