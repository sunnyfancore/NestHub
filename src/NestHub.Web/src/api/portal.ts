import { http } from '@/api/http'
import type { BingWallpaper, LinkProbeResult, PortalResponse, PortalSearchResult, PortalWidgetsData } from '@/types/models'

export async function getPortal(publicView?: boolean, privacyToken?: string): Promise<PortalResponse> {
  const params: Record<string, unknown> = {}
  if (publicView) params.publicView = true
  const headers = privacyToken ? { 'X-Privacy-Token': privacyToken } : undefined
  const { data } = await http.get<PortalResponse>('/portal', { params, headers })
  return data
}

export type PortalFetchResult =
  | { notModified: false; data: PortalResponse; etag: string | null }
  | { notModified: true; etag: string | null }

/** 拉取门户数据。传入 etag 时发送 If-None-Match，304 表示调用方持有的数据仍然有效，响应体不会被解析。 */
export async function fetchPortalConditional(
  publicView: boolean,
  options: { etag?: string | null; signal?: AbortSignal; privacyToken?: string } = {},
): Promise<PortalFetchResult> {
  const headers: Record<string, string> = {}
  if (options.etag && !options.privacyToken) headers['If-None-Match'] = options.etag
  if (options.privacyToken) headers['X-Privacy-Token'] = options.privacyToken
  const response = await http.get<PortalResponse>('/portal', {
    params: publicView ? { publicView: true } : {},
    headers: Object.keys(headers).length ? headers : undefined,
    signal: options.signal,
    validateStatus: status => (status >= 200 && status < 300) || status === 304,
  })
  const header = response.headers.etag
  const etag = typeof header === 'string' && header ? header : null
  if (response.status === 304) return { notModified: true, etag }
  return { notModified: false, data: response.data, etag }
}

export async function searchPortal(keyword: string, publicView?: boolean, privacyToken?: string): Promise<PortalSearchResult[]> {
  const params: Record<string, unknown> = { keyword }
  if (publicView) params.publicView = true
  const headers = privacyToken ? { 'X-Privacy-Token': privacyToken } : undefined
  const { data } = await http.get<PortalSearchResult[]>('/portal/search', { params, headers })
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

export async function getBingWallpaper(): Promise<BingWallpaper> {
  const { data } = await http.get<BingWallpaper>('/portal/wallpaper/bing', { timeout: 10000 })
  return data
}

export async function unlockPrivacy(payload: { pin?: string; password?: string }): Promise<{ unlockToken: string; expiresAtUtc: string }> {
  const { data } = await http.post<{ unlockToken: string; expiresAtUtc: string }>('/portal/privacy/unlock', payload)
  return data
}

export async function submitPublicLink(payload: {
  title: string
  url: string
  description?: string
  suggestedCategory?: string
  submitterName?: string
  publicView?: boolean
}): Promise<{ id: string; message: string }> {
  const { publicView, ...body } = payload
  const { data } = await http.post<{ id: string; message: string }>('/portal/submissions', body, {
    params: publicView ? { publicView: true } : undefined,
  })
  return data
}

export async function probePortalLinks(
  ids: string[],
  publicView?: boolean,
  privacyToken?: string,
): Promise<LinkProbeResult[]> {
  const params = publicView ? { publicView: true } : undefined
  const headers = privacyToken ? { 'X-Privacy-Token': privacyToken } : undefined
  const { data } = await http.post<{ results: LinkProbeResult[] }>('/portal/links/probe', { ids }, { params, headers, timeout: 25000 })
  return data.results ?? []
}
