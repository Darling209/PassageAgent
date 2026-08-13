/* eslint-disable */
// @ts-ignore
import request from '@/request'

/** 每日签到 POST /check-in */
export async function checkIn(options?: { [key: string]: any }) {
  return request<API.BaseResponseCheckInVO>('/check-in', {
    method: 'POST',
    ...(options || {}),
  })
}

/** 获取今日签到状态 GET /check-in/status */
export async function getCheckInStatus(options?: { [key: string]: any }) {
  return request<API.BaseResponseCheckInVO>('/check-in/status', {
    method: 'GET',
    ...(options || {}),
  })
}
