import { http } from '@/api/http'
import type { PortalResponse, PortalSearchResult, PortalWidgetsData } from '@/types/models'

export async function getPortal(publicView?: boolean): Promise<PortalResponse> {
  const params: Record<string, unknown> = {}
  if (publicView) params.publicView = true
  const { data } = await http.get<PortalResponse>('/portal', { params })
  return data
}

export type PortalFetchResult =
  | { notModified: false; data: PortalResponse; etag: string | null }
  | { notModified: true; etag: string | null }

/** 拉取门户数据。传入 etag 时发送 If-None-Match，304 表示调用方持有的数据仍然有效，响应体不会被解析。 */
export async function fetchPortalConditional(
  publicView: boolean,
  options: { etag?: string | null; signal?: AbortSignal } = {},
): Promise<PortalFetchResult> {
  const response = await http.get<PortalResponse>('/portal', {
    params: publicView ? { publicView: true } : {},
    headers: options.etag ? { 'If-None-Match': options.etag } : undefined,
    signal: options.signal,
    validateStatus: status => (status >= 200 && status < 300) || status === 304,
  })
  const header = response.headers.etag
  const etag = typeof header === 'string' && header ? header : null
  if (response.status === 304) return { notModified: true, etag }
  return { notModified: false, data: response.data, etag }
}

export async function searchPortal(keyword: string, publicView?: boolean): Promise<PortalSearchResult[]> {
  const params: Record<string, unknown> = { keyword }
  if (publicView) params.publicView = true
  const { data } = await http.get<PortalSearchResult[]>('/portal/search', { params })
  return data
}

export async function clickPortalLink(id: string): Promise<void> {
  await http.post(`/portal/links/${id}/click`)
}

export async function getPortalWidgets(): Promise<PortalWidgetsData> {
  const { data } = await http.get<PortalWidgetsData>('/portal/widgets')
  return data
}

export async function updatePortalWidgets(payload: {
  noteContent: string
  todos: PortalWidgetsData['todos']
}): Promise<PortalWidgetsData> {
  const { data } = await http.put<PortalWidgetsData>('/portal/widgets', payload)
  return data
}
