import type { PortalCategory, PortalLink, PortalResponse } from '@/types/models'

let pending: Promise<void> | undefined

/** 所有图标共享样式加载，失败后允许下次重试。 */
export function ensureFontAwesome(): Promise<void> {
  return pending ??= import('font-awesome/css/font-awesome.min.css').then(() => {}).catch(error => {
    pending = undefined
    throw error
  })
}

/** 兼容存量图标写法，只接受单个图标名。 */
export function normalizeFaClass(icon?: string | null): string {
  if (typeof icon !== 'string') return ''
  const name = icon.trim().replace(/^fa\s+fa-|^fa-/, '')
  return name !== 'fa' && !name.startsWith('fa-') && /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(name)
    ? `fa fa-${name}` : ''
}

/** 按分类树和置顶链接判断是否存在自定义图标。 */
export function portalHasConfiguredFaIcons(portal: PortalResponse | null | undefined): boolean {
  const hasLinkIcon = (link: PortalLink) => !!normalizeFaClass(link.fontIcon)
  const hasIcon = (category: PortalCategory): boolean => !!normalizeFaClass(category.icon) ||
    !!category.links?.some(hasLinkIcon) || !!category.children?.some(hasIcon)
  return !!portal?.categories?.some(hasIcon) || !!portal?.featuredLinks?.some(hasLinkIcon)
}
