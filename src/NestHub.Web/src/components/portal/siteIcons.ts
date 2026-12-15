import { createHttpClient } from '@/api/http'

const anonymousHttp = createHttpClient({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api',
  timeout: 6500,
  auth: false,
})

const discoveries = new Map<string, Promise<string[]>>()
const waiting: Array<() => void> = []
let active = 0
const SUCCESS_KEY = 'nesthub.icon-success.v4'
const successes = new Map<string, { source: string; expires: number }>()
const failures = new Map<string, number>()
let saveTimer: ReturnType<typeof setTimeout> | undefined

/** 同源书签共享默认图标，自定义图标单独缓存，避免覆盖同站点的其他书签。 */
export function iconCacheKey(url: string, iconUrl?: string | null): string {
  try {
    const origin = new URL(url).origin
    return iconUrl ? JSON.stringify([origin, iconUrl]) : origin
  } catch { return '' }
}

/** 失败按实际请求地址隔离，过期后允许重试。 */
export function iconFailed(source: string): boolean {
  const expires = failures.get(source)
  if (!expires) return false
  if (expires > Date.now()) return true
  failures.delete(source)
  return false
}

/** 清除失效的首选图标并短暂跳过该地址。 */
export function rememberIconFailure(key: string, source: string) {
  if (!source.startsWith('data:')) {
    failures.set(source, Date.now() + 600000)
    if (failures.size > 1024) failures.delete(failures.keys().next().value!)
  }
  if (successes.get(key)?.source === source) {
    successes.delete(key)
    scheduleSave()
  }
}

function scheduleSave() {
  if (saveTimer !== undefined) return
  saveTimer = setTimeout(() => {
    saveTimer = undefined
    try { localStorage.setItem(SUCCESS_KEY, JSON.stringify([...successes])) } catch { /* 仍保留内存缓存。 */ }
  }, 500)
}

try {
  const saved = JSON.parse(localStorage.getItem(SUCCESS_KEY) || '[]')
  if (Array.isArray(saved)) for (const item of saved.slice(-256)) {
    if (Array.isArray(item) && typeof item[0] === 'string' && typeof item[1]?.source === 'string' && item[1].expires > Date.now()) successes.set(item[0], item[1])
  }
} catch { /* Storage is optional; icon loading still works. */ }

/** 查找尚未过期的图标地址。 */
export function rememberedIcon(key: string): string {
  const entry = successes.get(key)
  if (!entry || entry.expires <= Date.now()) { successes.delete(key); return '' }
  return entry.source
}

/** 批量持久化已成功加载的图标。 */
export function rememberIcon(key: string, source: string) {
  if (!key || !source || source.startsWith('data:') || key.includes('data:')) return
  failures.delete(source)
  if (rememberedIcon(key) === source) return
  successes.delete(key)
  successes.set(key, { source, expires: Date.now() + 12 * 60 * 60 * 1000 })
  if (successes.size > 256) successes.delete(successes.keys().next().value!)
  scheduleSave()
}

// Fetch remote icons through NestHub so HTTP authentication cannot open browser dialogs.
export function safeIconSource(source: string): string {
  if (!source.trim()) return ''
  if (/^data:image\/(?:png|jpeg|gif|webp|svg\+xml|x-icon|avif)[;,]/i.test(source)) return source
  try {
    const icon = new URL(source, window.location.href)
    if (!['http:', 'https:'].includes(icon.protocol) || icon.username || icon.password) return ''
    if (icon.origin === window.location.origin) return icon.href
    // Known public favicon services are safe to load directly; never visit the
    // bookmarked site's authentication endpoint to obtain its default icon.
    if (icon.protocol === 'https:' && !icon.port && (
      (icon.hostname === 'favicon.png.pub' && icon.pathname.startsWith('/v1/')) ||
      (icon.hostname === 't0.gstatic.cn' && icon.pathname === '/faviconV2') ||
      (icon.hostname === 'favicon.im') ||
      (icon.hostname === 'icons.duckduckgo.com' && icon.pathname.startsWith('/ip3/'))
    )) return icon.href
    return `${import.meta.env.VITE_API_BASE_URL || '/api'}/site-icons/image?url=${encodeURIComponent(icon.href)}`
  } catch { return '' }
}

/** 拦截内网站点，避免向公共图标服务发送内网地址。 */
export function isPrivateHost(hostname: string): boolean {
  const host = hostname.toLowerCase().replace(/^\[|\]$/g, '')
  return (
    !host ||
    !host.includes('.') ||
    host === 'localhost' ||
    host === '::1' ||
    host.endsWith('.local') ||
    host.endsWith('.lan') ||
    host.endsWith('.internal') ||
    (host.includes(':') && /^(?:fc|fd|fe80:)/i.test(host)) ||
    /^127\./.test(host) ||
    /^10\./.test(host) ||
    /^192\.168\./.test(host) ||
    /^172\.(1[6-9]|2\d|3[01])\./.test(host)
  )
}

export function serviceSiteIcons(url: string): string[] {
  try {
    const site = new URL(url)
    if (!['http:', 'https:'].includes(site.protocol) || site.username || site.password) return []
    if (isPrivateHost(site.hostname)) return []
    // Google faviconV2 returns a detectable 16x16 default globe when requesting size=64 for unknown/intranet domains,
    // unlike favicon.im / favicon.png.pub / duckduckgo which return indistinguishable 64x64 generic globes.
    return [
      `https://t0.gstatic.cn/faviconV2?client=SOCIAL&type=FAVICON&fallback_opts=TYPE,SIZE,URL&size=64&url=${encodeURIComponent(site.origin)}`,
    ]
  } catch { return [] }
}

function pump() {
  while (active < 4 && waiting.length) waiting.shift()?.()
}

export function discoverSiteIcons(url: string): Promise<string[]> {
  const cached = discoveries.get(url)
  if (cached) return cached
  const promise = new Promise<string[]>(resolve => {
    waiting.push(() => {
      active++
      // Anonymous discovery must not attach the NestHub login token to outbound websites.
      anonymousHttp.get<string[]>('/site-icons', {
        params: { url }, timeout: 6500,
      }).then(({ data }) => resolve(Array.isArray(data) ? data.filter(icon => /^https?:\/\//i.test(icon)).slice(0, 8) : []))
        .catch(() => resolve([]))
        .finally(() => { active--; pump() })
    })
    pump()
  })
  if (discoveries.size >= 512) discoveries.delete(discoveries.keys().next().value!)
  discoveries.set(url, promise)
  return promise
}

export function directSiteIcons(url: string): string[] {
  try {
    const site = new URL(url)
    if (!['http:', 'https:'].includes(site.protocol) || site.username || site.password) return []
    const directory = new URL('.', site)
    return [...new Set([
      new URL('/favicon.ico', site).href,
      new URL('favicon.ico', directory).href,
      new URL('/favicon.svg', site).href,
      new URL('/favicon.png', site).href,
      new URL('/apple-touch-icon.png', site).href,
    ])]
  } catch { return [] }
}
