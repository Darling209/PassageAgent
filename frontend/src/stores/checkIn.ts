import { defineStore } from 'pinia'
import { ref } from 'vue'
import { message } from 'ant-design-vue'
import { checkIn, getCheckInStatus } from '@/api/checkinController.ts'
import { useLoginUserStore } from '@/stores/loginUser.ts'

/**
 * 每日签到状态（顶栏与创建页共用的签到弹窗）
 */
export const useCheckInStore = defineStore('checkIn', () => {
  // 弹窗开关（全局共享）
  const visible = ref(false)
  // 今日是否已签到
  const checkedInToday = ref(false)
  // 签到请求中
  const loading = ref(false)

  // 打开签到弹窗
  function openModal() {
    visible.value = true
  }

  // 关闭签到弹窗
  function closeModal() {
    visible.value = false
  }

  // 获取今日签到状态
  async function fetchStatus() {
    const res = await getCheckInStatus()
    if (res.data.code === 0 && res.data.data) {
      checkedInToday.value = res.data.data.checkedIn ?? false
    }
  }

  // 执行签到
  async function doCheckIn() {
    loading.value = true
    try {
      const res = await checkIn()
      if (res.data.code === 0 && res.data.data) {
        checkedInToday.value = true
        // 刷新登录用户信息，同步最新配额
        await useLoginUserStore().fetchLoginUser()
        message.success('签到成功，创作配额 +1')
        closeModal()
        return true
      }
      message.error(res.data.message || '签到失败')
      return false
    } finally {
      loading.value = false
    }
  }

  return { visible, checkedInToday, loading, openModal, closeModal, fetchStatus, doCheckIn }
})
