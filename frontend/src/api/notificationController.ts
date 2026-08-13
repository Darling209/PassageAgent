/* eslint-disable */
// @ts-ignore
import request from '@/request'

/** 分页查询通知列表 GET /notification/list */
export async function listNotifications(
  params?: API.PageNotificationVO & { pageNum?: number; pageSize?: number },
  options?: { [key: string]: any },
) {
  return request<API.BaseResponsePageNotificationVO>('/notification/list', {
    method: 'GET',
    params,
    ...(options || {}),
  })
}

/** 未读通知数 GET /notification/unread-count */
export async function getUnreadCount(options?: { [key: string]: any }) {
  return request<API.BaseResponseNotificationCount>('/notification/unread-count', {
    method: 'GET',
    ...(options || {}),
  })
}

/** 标记已读 POST /notification/read */
export async function markNotificationRead(ids: number[], options?: { [key: string]: any }) {
  return request<API.BaseResponseBoolean>('/notification/read', {
    method: 'POST',
    data: { ids },
    ...(options || {}),
  })
}

/** 全部标记已读 POST /notification/read-all */
export async function markAllNotificationsRead(options?: { [key: string]: any }) {
  return request<API.BaseResponseBoolean>('/notification/read-all', {
    method: 'POST',
    ...(options || {}),
  })
}
