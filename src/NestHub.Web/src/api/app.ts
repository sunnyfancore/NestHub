import { http } from '@/api/http'
import type { DashboardSummary } from '@/types/models'

export interface AppInfo {
  runtimeVersion: string
  appVersion: string
  categoryCount: number
  linkCount: number
  tenantName: string
}

export async function getAppInfo(targetTenantId?: string): Promise<AppInfo> {
  const params = targetTenantId ? { targetTenantId } : {}
  const { data } = await http.get<AppInfo>('/app-info', { params })
  return data
}

export async function getDashboardSummary(targetTenantId?: string): Promise<DashboardSummary> {
  const params = targetTenantId ? { targetTenantId } : {}
  const { data } = await http.get<DashboardSummary>('/dashboard/summary', { params })
  return data
}
