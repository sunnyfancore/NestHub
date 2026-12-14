import { http } from '@/api/http'

export interface ShareLinkItem {
  id: string
  shareCode: string
  categoryId: string
  categoryName: string
  hasPassword: boolean
  note?: string | null
  expireAt?: string | null
  createdAt: string
  /** 已访问次数。 */
  viewCount?: number
  /** 最大访问次数，null 表示不限。 */
  maxViews?: number | null
  lastViewedAt?: string | null
}

export interface SaveShareLinkRequest {
  neverExpires?: boolean
  categoryId: string
  password?: string
  note?: string
  expireAt?: string | null
  /** 最大访问次数，null 表示不限，1 即阅后即焚。 */
  maxViews?: number | null
}

export async function getShareLinks(): Promise<ShareLinkItem[]> {
  const { data } = await http.get<ShareLinkItem[]>('/shares')
  return data
}

export async function createShareLink(payload: SaveShareLinkRequest): Promise<ShareLinkItem> {
  const { data } = await http.post<ShareLinkItem>('/shares', payload)
  return data
}

export async function deleteShareLink(id: string): Promise<void> {
  await http.delete(`/shares/${id}`)
}
