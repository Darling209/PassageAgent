// @ts-ignore
/* eslint-disable */
import request from '@/request'

/** 获取文件信息 GET /file/${param0} */
export async function getFile(
  params: { fileId: string },
  options?: { [key: string]: any }
) {
  const { fileId: param0, ...queryParams } = params
  return request<API.BaseResponseReferenceFile>(`/file/${param0}`, {
    method: 'GET',
    params: { ...queryParams },
    ...(options || {}),
  })
}

/** 删除文件附件 DELETE /file/${param0} */
export async function deleteFile(
  params: { fileId: string },
  options?: { [key: string]: any }
) {
  const { fileId: param0, ...queryParams } = params
  return request<API.BaseResponseBoolean>(`/file/${param0}`, {
    method: 'DELETE',
    params: { ...queryParams },
    ...(options || {}),
  })
}
