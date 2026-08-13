<template>
  <a-modal
    :open="checkInStore.visible"
    :footer="null"
    :closable="true"
    :mask-closable="false"
    width="400px"
    title="每日签到"
    class="checkin-modal"
    @cancel="checkInStore.closeModal()"
  >
    <div class="checkin-body">
      <!-- 已签到状态 -->
      <div v-if="checkInStore.checkedInToday" class="checkin-done">
        <CheckCircleFilled class="done-icon" />
        <p class="done-text">今日已签到</p>
        <p class="done-sub">创作配额已到账，明天再来吧</p>
      </div>

      <!-- 未签到状态 -->
      <div v-else class="checkin-todo">
        <CalendarOutlined class="todo-icon" />
        <p class="todo-text">每日首次签到可获得 1 次创作配额</p>
        <a-button
          type="primary"
          size="large"
          :loading="checkInStore.loading"
          class="checkin-btn"
          @click="checkInStore.doCheckIn()"
        >
          <template #icon>
            <GiftOutlined />
          </template>
          立即签到
        </a-button>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { CheckCircleFilled, CalendarOutlined, GiftOutlined } from '@ant-design/icons-vue'
import { useCheckInStore } from '@/stores/checkIn.ts'

const checkInStore = useCheckInStore()
</script>

<style scoped>
.checkin-body {
  padding: 16px 0 8px;
  text-align: center;
}

.checkin-done .done-icon {
  font-size: 48px;
  color: var(--color-primary);
}

.checkin-done .done-text {
  margin: 12px 0 4px;
  font-size: 17px;
  font-weight: 600;
  color: var(--color-text);
}

.checkin-done .done-sub {
  margin: 0;
  font-size: 13px;
  color: var(--color-text-secondary);
}

.checkin-todo .todo-icon {
  font-size: 48px;
  color: var(--color-primary);
}

.checkin-todo .todo-text {
  margin: 12px 0 20px;
  font-size: 14px;
  color: var(--color-text-secondary);
}

.checkin-btn {
  min-width: 160px;
  height: 44px;
  border-radius: var(--radius-md);
  font-weight: 600;
  background: var(--gradient-primary);
  border: none;
  box-shadow: var(--shadow-green);
}

.checkin-btn:hover {
  opacity: 0.9;
  box-shadow: 0 6px 20px rgba(34, 197, 94, 0.35);
}
</style>
