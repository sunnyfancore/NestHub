import { http } from '@/api/http'
import type { ApiKeyItem, ApiKeyScope, CreatedApiKey } from '@/types/models'

export async function getApiKeys(): Promise<ApiKeyItem[]> {
  const { data } = await http.get<ApiKeyItem[]>('/api-keys')
  return data
}

/** 创建长期 API Key；expiresInDays 为空表示永不过期。 */
export async function createApiKey(payload: {
  name: string
  scopes: ApiKeyScope
  expiresInDays?: number | null
}): Promise<CreatedApiKey> {
  const { data } = await http.post<CreatedApiKey>('/api-keys', payload)
  return data
}

export async function revokeApiKey(id: string): Promise<void> {
  await http.delete(`/api-keys/${id}`)
}
