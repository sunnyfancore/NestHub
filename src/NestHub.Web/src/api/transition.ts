import { http } from '@/api/http'

export interface TransitionSetting {
  isEnabled: boolean
  visitorStaySeconds: number
  adminStaySeconds: number
  adScript1?: string | null
  adScript2?: string | null
}

export async function getTransitionSetting(targetTenantId?: string): Promise<TransitionSetting> {
  const params = targetTenantId ? { targetTenantId } : {}
  const { data } = await http.get<TransitionSetting>('/transition', { params })
  return data
}

export async function updateTransitionSetting(
  payload: TransitionSetting,
  targetTenantId?: string,
): Promise<TransitionSetting> {
  const params = targetTenantId ? { targetTenantId } : {}
  const { data } = await http.put<TransitionSetting>('/transition', payload, { params })
  return data
}
