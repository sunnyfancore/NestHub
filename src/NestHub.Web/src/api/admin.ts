import { http } from '@/api/http'
import type {
  BookmarkImportResult,
  AdminCategoryItem,
  AdminLinkItem,
  AdminThemeOption,
  DuplicateGroup,
  LinkBatchRequest,
  LinkHealthCheckResult,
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
