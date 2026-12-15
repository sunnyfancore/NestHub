import { http } from '@/api/http'
import type { DashboardSummary } from '@/types/models'

export interface AppInfo {
  runtimeVersion: string
  appVersion: string
  categoryCount: number
  linkCount: number
  tenantName: string
}

export async function getAppInfo(): Promise<AppInfo> {
  const { data } = await http.get<AppInfo>('/app-info')
  return data
}

export async function getDashboardSummary(): Promise<DashboardSummary> {
  const { data } = await http.get<DashboardSummary>('/dashboard/summary')
  return data
}
