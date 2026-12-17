import { http } from '@/api/http'
import type {
  BookmarkImportResult,
  AdminCategoryItem,
  AdminLinkItem,
  AdminThemeOption,
  AiConfig,
  AiSuggestion,
  BackupConfig,
  BackupRunResult,
  BrokenIconItem,
  DuplicateGroup,
  LinkBatchRequest,
  LinkHealthCheckResult,
  LinkSubmissionItem,
  NotificationConfig,
  RefreshIconsResult,
  RestoreMode,
  RestorePreview,
  RestoreResult,
  RestoreShareStrategy,
  SaveAiConfigRequest,
  SaveBackupConfigRequest,
  SaveNotificationConfigRequest,
  SecurityAuditLog,
  ServerBackupFileItem,
  TrashResponse,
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
  targetTenantId?: string,
): Promise<BookmarkImportResult> {
  const formData = new FormData()
  if (categoryId) formData.append('categoryId', categoryId)
  formData.append('skipDuplicates', skipDuplicates ? 'true' : 'false')
  formData.append('file', file)

  const { data } = await http.post<BookmarkImportResult>('/admin/import', formData, {
    params: tenantParams(targetTenantId),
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

// ── Trash / Soft-Delete ──

export async function getTrash(targetTenantId?: string): Promise<TrashResponse> {
  const { data } = await http.get<TrashResponse>('/admin/trash', { params: tenantParams(targetTenantId) })
  return data
}

export async function restoreTrash(
  payload: { categoryIds?: string[]; linkIds?: string[] },
  targetTenantId?: string,
): Promise<{ categoriesRestored: number; linksRestored: number }> {
  const { data } = await http.post<{ categoriesRestored: number; linksRestored: number }>(
    '/admin/trash/restore',
    payload,
    { params: tenantParams(targetTenantId) },
  )
  return data
}

export async function purgeTrash(
  payload: { categoryIds?: string[]; linkIds?: string[]; purgeAll?: boolean },
  targetTenantId?: string,
): Promise<{ categoriesPurged: number; linksPurged: number }> {
  const { data } = await http.delete<{ categoriesPurged: number; linksPurged: number }>(
    '/admin/trash',
    { data: payload, params: tenantParams(targetTenantId) },
  )
  return data
}

// ── Privacy PIN ──

export async function getPrivacyPinStatus(): Promise<{ configured: boolean }> {
  const { data } = await http.get<{ configured: boolean }>('/auth/privacy-pin')
  return data
}

export async function updatePrivacyPin(payload: { currentPassword: string; pin: string }): Promise<{ configured: boolean }> {
  const { data } = await http.put<{ configured: boolean }>('/auth/privacy-pin', payload)
  return data
}

// ── AI Smart Organizer (BYOK) ──

export async function getAiConfig(targetTenantId?: string): Promise<AiConfig> {
  const { data } = await http.get<AiConfig>('/admin/ai/config', { params: tenantParams(targetTenantId) })
  return data
}

export async function updateAiConfig(payload: SaveAiConfigRequest, targetTenantId?: string): Promise<AiConfig> {
  const { data } = await http.put<AiConfig>('/admin/ai/config', payload, { params: tenantParams(targetTenantId) })
  return data
}

export async function testAiConfig(targetTenantId?: string): Promise<{ ok: boolean; message: string; latencyMs: number }> {
  const { data } = await http.post<{ ok: boolean; message: string; latencyMs: number }>(
    '/admin/ai/test',
    {},
    { params: tenantParams(targetTenantId), timeout: 30000 },
  )
  return data
}

export async function suggestLinkWithAi(
  payload: { url: string; title?: string; description?: string; categoryId?: string; linkId?: string },
  targetTenantId?: string,
): Promise<AiSuggestion> {
  const { data } = await http.post<AiSuggestion>('/admin/ai/suggest', payload, {
    params: tenantParams(targetTenantId),
    timeout: 30000,
  })
  return data
}

export async function previewAiOrganize(
  payload: {
    linkIds: string[]
    options: import('@/types/models').AiOrganizeOptions
    extraCategories?: import('@/types/models').AiExtraCategory[]
    customPrompt?: string
  },
  targetTenantId?: string,
): Promise<import('@/types/models').AiOrganizePreviewResult> {
  const { data } = await http.post<import('@/types/models').AiOrganizePreviewResult>(
    '/admin/ai/organize/preview',
    payload,
    { params: tenantParams(targetTenantId), timeout: 100000 },
  )
  return data
}

export async function applyAiOrganize(
  changes: import('@/types/models').AiOrganizeChangeInput[],
  targetTenantId?: string,
  autoSnapshot = false,
): Promise<import('@/types/models').AiOrganizeApplyResult> {
  const { data } = await http.post<import('@/types/models').AiOrganizeApplyResult>(
    '/admin/ai/organize/apply',
    { changes, autoSnapshot },
    { params: tenantParams(targetTenantId), timeout: 60000 },
  )
  return data
}

export async function planAiCategories(
  options: import('@/types/models').AiCategoryPlanOptions,
  targetTenantId?: string,
): Promise<import('@/types/models').AiCategoryPlanResult> {
  const { data } = await http.post<import('@/types/models').AiCategoryPlanResult>(
    '/admin/ai/categories/plan',
    options,
    { params: tenantParams(targetTenantId), timeout: 100000 },
  )
  return data
}

export async function applyAiCategories(
  actions: import('@/types/models').AiCategoryAction[],
  targetTenantId?: string,
  autoSnapshot = false,
): Promise<import('@/types/models').AiCategoryApplyResult> {
  const { data } = await http.post<import('@/types/models').AiCategoryApplyResult>(
    '/admin/ai/categories/apply',
    { actions, autoSnapshot },
    { params: tenantParams(targetTenantId), timeout: 60000 },
  )
  return data
}

export async function planAiTags(
  customPrompt?: string,
  targetTenantId?: string,
): Promise<import('@/types/models').AiTagPlanResult> {
  const { data } = await http.post<import('@/types/models').AiTagPlanResult>(
    '/admin/ai/tags/plan',
    customPrompt?.trim() ? { customPrompt: customPrompt.trim() } : {},
    { params: tenantParams(targetTenantId), timeout: 90000 },
  )
  return data
}

export async function applyAiTags(
  groups: Array<{ target: string; sources: string[] }>,
  targetTenantId?: string,
): Promise<import('@/types/models').AiTagApplyResult> {
  const { data } = await http.post<import('@/types/models').AiTagApplyResult>(
    '/admin/ai/tags/apply',
    { groups },
    { params: tenantParams(targetTenantId), timeout: 60000 },
  )
  return data
}

export async function planAiDiscover(
  payload: import('@/types/models').AiDiscoverPlanInput,
  targetTenantId?: string,
): Promise<import('@/types/models').AiDiscoverPlanResult> {
  const { data } = await http.post<import('@/types/models').AiDiscoverPlanResult>(
    '/admin/ai/discover/plan',
    payload,
    { params: tenantParams(targetTenantId), timeout: 120000 },
  )
  return data
}

export async function applyAiDiscover(
  items: import('@/types/models').AiDiscoverApplyItem[],
  targetTenantId?: string,
): Promise<import('@/types/models').AiDiscoverApplyResult> {
  const { data } = await http.post<import('@/types/models').AiDiscoverApplyResult>(
    '/admin/ai/discover/apply',
    { items },
    { params: tenantParams(targetTenantId), timeout: 60000 },
  )
  return data
}

// ── Alert Notifications (SuperAdmin) ──

export async function getNotificationConfig(): Promise<NotificationConfig> {
  const { data } = await http.get<NotificationConfig>('/admin/notifications/config')
  return data
}

export async function updateNotificationConfig(payload: SaveNotificationConfigRequest): Promise<NotificationConfig> {
  const { data } = await http.put<NotificationConfig>('/admin/notifications/config', payload)
  return data
}

export async function testNotificationConfig(): Promise<{ ok: boolean; message: string }> {
  const { data } = await http.post<{ ok: boolean; message: string }>('/admin/notifications/test', {}, { timeout: 25000 })
  return data
}

// ── Visitor Link Submissions ──

export async function getSubmissions(
  status: 'pending' | 'approved' | 'rejected' | 'all' = 'pending',
  targetTenantId?: string,
): Promise<LinkSubmissionItem[]> {
  const { data } = await http.get<LinkSubmissionItem[]>('/admin/submissions', {
    params: { ...tenantParams(targetTenantId), status },
  })
  return data
}

export async function approveSubmission(
  id: string,
  payload: { categoryId: string; title?: string; url?: string; description?: string; tags?: string },
  targetTenantId?: string,
): Promise<{ message?: string }> {
  const { data } = await http.post<{ message?: string }>(
    `/admin/submissions/${encodeURIComponent(id)}/approve`,
    payload,
    { params: tenantParams(targetTenantId) },
  )
  return data
}

export async function rejectSubmission(id: string, targetTenantId?: string): Promise<void> {
  await http.post(`/admin/submissions/${encodeURIComponent(id)}/reject`, {}, { params: tenantParams(targetTenantId) })
}

export async function deleteSubmission(id: string, targetTenantId?: string): Promise<void> {
  await http.delete(`/admin/submissions/${encodeURIComponent(id)}`, { params: tenantParams(targetTenantId) })
}
