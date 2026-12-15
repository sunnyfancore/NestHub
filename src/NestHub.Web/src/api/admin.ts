import { http } from '@/api/http'
import type {
  BookmarkImportResult,
  AdminCategoryItem,
  AdminLinkItem,
  AdminThemeOption,
  BackupConfig,
  BackupRunResult,
  BrokenIconItem,
  DuplicateGroup,
  LinkBatchRequest,
  LinkHealthCheckResult,
  RefreshIconsResult,
  RestoreMode,
  RestorePreview,
  RestoreResult,
  RestoreShareStrategy,
  SaveBackupConfigRequest,
  SecurityAuditLog,
  ServerBackupFileItem,
} from '@/types/models'

function tenantParams(targetTenantId?: string) {
  return targetTenantId ? { targetTenantId } : {}
}

export async function getAdminCategories(targetTenantId?: string): Promise<AdminCategoryItem[]> {
  const params = targetTenantId ? { targetTenantId } : {}
  const { data } = await http.get<AdminCategoryItem[]>('/admin/categories', { params })
  return data
}

export async function getAdminLinks(params?: {
  keyword?: string
  categoryId?: string
  targetTenantId?: string
}): Promise<AdminLinkItem[]> {
  const { data } = await http.get<AdminLinkItem[]>('/admin/links', { params })
  return data
}

export async function getAdminThemes(): Promise<AdminThemeOption[]> {
  const { data } = await http.get<AdminThemeOption[]>('/admin/themes')
  return data
}

export async function importBookmarks(
  categoryId: string | undefined,
  file: File,
  skipDuplicates = true,
): Promise<BookmarkImportResult> {
  const formData = new FormData()
  if (categoryId) formData.append('categoryId', categoryId)
  formData.append('skipDuplicates', skipDuplicates ? 'true' : 'false')
  formData.append('file', file)

  const { data } = await http.post<BookmarkImportResult>('/admin/import', formData, {
    headers: {
      'Content-Type': 'multipart/form-data',
    },
  })

  return data
}

export async function exportBackup(): Promise<{
  site: Record<string, unknown>
  categories: AdminCategoryItem[]
  links: AdminLinkItem[]
}> {
  const { data } = await http.get('/admin/export')
  return data
}

export async function exportBookmarkHtml(): Promise<Blob> {
  const { data } = await http.get('/admin/export-bookmarks', {
    responseType: 'blob',
  })
  return data as Blob
}

/** 触发链接健康巡检；不传 linkIds 时巡检当前租户全部链接。 */
export async function runLinkHealthCheck(targetTenantId?: string, linkIds?: string[]): Promise<LinkHealthCheckResult> {
  const { data } = await http.post<LinkHealthCheckResult>(
    '/admin/links/health-check',
    linkIds?.length ? { linkIds } : {},
    { params: tenantParams(targetTenantId), timeout: 120000 },
  )
  return data
}

export async function batchLinks(payload: LinkBatchRequest, targetTenantId?: string): Promise<{ affected: number }> {
  const { data } = await http.post<{ affected: number }>('/admin/links/batch', payload, { params: tenantParams(targetTenantId) })
  return data
}

export async function getDuplicateLinks(targetTenantId?: string): Promise<DuplicateGroup[]> {
  const { data } = await http.get<DuplicateGroup[]>('/admin/links/duplicates', { params: tenantParams(targetTenantId) })
  return data
}

/** 合并重复链接：保留 keepId，删除 removeIds 并把点击数与标签并入保留项。 */
export async function mergeDuplicateLinks(keepId: string, removeIds: string[], targetTenantId?: string): Promise<{ removed: number }> {
  const { data } = await http.post<{ removed: number }>(
    '/admin/links/duplicates/merge',
    { keepId, removeIds },
    { params: tenantParams(targetTenantId) },
  )
  return data
}

/** 预览 JSON 备份恢复效果，不写入任何数据。支持单租户和全租户自动备份包。 */
export async function previewRestore(
  backup: unknown,
  targetTenantId?: string,
  sourceTenantId?: string,
): Promise<RestorePreview> {
  const params: Record<string, string> = {}
  if (targetTenantId) params.targetTenantId = targetTenantId
  if (sourceTenantId) params.sourceTenantId = sourceTenantId
  const { data } = await http.post<RestorePreview>('/admin/restore/preview', backup, { params })
  return data
}

/** 执行 JSON 备份恢复：merge 跳过已存在的链接，replace 先清空当前租户的分类与链接。 */
export async function restoreBackup(
  payload: {
    mode: RestoreMode
    restoreSite: boolean
    restoreWidgets?: boolean
    shareStrategy?: RestoreShareStrategy
    backup: unknown
    sourceTenantId?: string
  },
  targetTenantId?: string,
): Promise<RestoreResult> {
  const { data } = await http.post<RestoreResult>('/admin/restore', payload, {
    params: tenantParams(targetTenantId),
    timeout: 120000,
  })
  return data
}

export async function listServerBackupFiles(): Promise<ServerBackupFileItem[]> {
  const { data } = await http.get<ServerBackupFileItem[]>('/admin/backup/files')
  return data
}

export async function previewServerBackupFile(
  fileName: string,
  sourceTenantId?: string,
): Promise<RestorePreview> {
  const params = sourceTenantId ? { sourceTenantId } : {}
  const { data } = await http.post<RestorePreview>(
    `/admin/backup/files/${encodeURIComponent(fileName)}/preview`,
    {},
    { params, timeout: 60000 },
  )
  return data
}

export async function restoreServerBackupFile(
  fileName: string,
  payload: {
    mode: RestoreMode
    restoreSite: boolean
    restoreWidgets?: boolean
    shareStrategy?: RestoreShareStrategy
    sourceTenantId?: string
  },
): Promise<RestoreResult> {
  const { data } = await http.post<RestoreResult>(
    `/admin/backup/files/${encodeURIComponent(fileName)}/restore`,
    payload,
    { timeout: 120000 },
  )
  return data
}

export async function getBrokenIcons(targetTenantId?: string): Promise<BrokenIconItem[]> {
  const { data } = await http.get<BrokenIconItem[]>('/admin/links/broken-icons', {
    params: tenantParams(targetTenantId),
  })
  return data
}

export async function refreshBrokenIcons(
  targetTenantId?: string,
  linkIds?: string[],
): Promise<RefreshIconsResult> {
  const { data } = await http.post<RefreshIconsResult>(
    '/admin/links/refresh-icons',
    linkIds?.length ? { linkIds } : {},
    { params: tenantParams(targetTenantId), timeout: 120000 },
  )
  return data
}

export async function getBackupConfig(): Promise<BackupConfig> {
  const { data } = await http.get<BackupConfig>('/admin/backup/config')
  return data
}

export async function updateBackupConfig(payload: SaveBackupConfigRequest): Promise<{ message: string }> {
  const { data } = await http.put<{ message: string }>('/admin/backup/config', payload)
  return data
}

export async function testBackupWebdav(): Promise<{ message: string }> {
  const { data } = await http.post<{ message: string }>('/admin/backup/webdav-test', {}, { timeout: 60000 })
  return data
}

export async function runBackupNow(): Promise<BackupRunResult> {
  const { data } = await http.post<BackupRunResult>('/admin/backup/run-now', {}, { timeout: 120000 })
  return data
}

export async function getSecurityAuditLogs(limit = 50): Promise<SecurityAuditLog[]> {
  const { data } = await http.get<SecurityAuditLog[]>('/security/audit-logs', { params: { limit } })
  return data
}
