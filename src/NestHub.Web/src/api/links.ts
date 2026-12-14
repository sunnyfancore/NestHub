import { http } from '@/api/http'
import type { LinkMetaResult, PortalLink, SavePortalLinkRequest } from '@/types/models'

function tenantParams(targetTenantId?: string) {
  return targetTenantId ? { targetTenantId } : {}
}

export async function createLink(payload: SavePortalLinkRequest, targetTenantId?: string): Promise<PortalLink> {
  const { data } = await http.post<PortalLink>('/links', payload, { params: tenantParams(targetTenantId) })
  return data
}

export async function updateLink(id: string, payload: SavePortalLinkRequest, targetTenantId?: string): Promise<PortalLink> {
  const { data } = await http.put<PortalLink>(`/links/${id}`, payload, { params: tenantParams(targetTenantId) })
  return data
}

export async function deleteLink(id: string, targetTenantId?: string): Promise<void> {
  await http.delete(`/links/${id}`, { params: tenantParams(targetTenantId) })
}

export async function sortLinks(orderedIds: string[], targetTenantId?: string): Promise<void> {
  await http.post('/links/sort', { orderedIds }, { params: tenantParams(targetTenantId) })
}

/** 抓取目标网页的标题、简介与候选图标。 */
export async function fetchLinkMeta(url: string): Promise<LinkMetaResult> {
  const { data } = await http.post<LinkMetaResult>('/links/fetch-meta', { url }, { timeout: 20000 })
  return data
}

/** 上传本地图标图片，返回可直接写入 iconUrl 的地址。 */
export async function uploadLinkIcon(file: File | Blob, targetTenantId?: string): Promise<string> {
  const formData = new FormData()
  formData.append('file', file, file instanceof File ? file.name : 'icon.png')
  const { data } = await http.post<{ iconUrl: string }>('/links/upload-icon', formData, {
    params: tenantParams(targetTenantId),
    headers: { 'Content-Type': 'multipart/form-data' },
  })
  return data.iconUrl
}
