import { isAxiosError } from 'axios'
import { onBeforeUnmount, onMounted, ref, toRaw, watch, type Ref } from 'vue'
import { http } from '@/api/http'
import { AUTH_TOKEN_KEY, useAuthStore } from '@/stores/auth'
import type { PortalResponse } from '@/types/models'

const CACHE_KEY = 'nesthub-portal-cache'
const VIEW_KEY = 'nesthub.public-view'
const CACHE_TTL = 30 * 86400000
type Source = 'cache' | 'network'
type Auth = ReturnType<typeof useAuthStore>
interface PortalOptions {
  saving?: Ref<boolean>
  /** 数据已赋值，DOM 相关初始化需在回调中等待 nextTick。 */
  onApplied?: (data: PortalResponse, source: Source) => void
}

interface RequestState {
  version: number
  session: number
  publicView: boolean
  controller: AbortController
  promise: Promise<PortalResponse>
  kind: 'prefetch' | 'background' | 'foreground'
  marker?: string
  completedAt?: number
}

let version = 0
let flight: RequestState | undefined

function cancelRequest() {
  version++
  flight?.controller.abort()
  flight = undefined
}

// 仅保存令牌摘要。非安全上下文没有 Web Crypto 时禁用登录态持久缓存。
async function cacheScope(token: string | null) {
  if (!token) return 'guest'
  if (!globalThis.crypto?.subtle) return null
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(token))
  return btoa(String.fromCharCode(...new Uint8Array(bytes)))
}

async function readCache(auth: Auth, publicView: boolean): Promise<PortalResponse | null> {
  try {
    if (auth.token && auth.expiresAtUtc && Date.parse(auth.expiresAtUtc) <= Date.now()) return null
    const scope = await cacheScope(auth.token)
    const raw = localStorage.getItem(CACHE_KEY)
    if (!scope || !raw) return null
    const cached = JSON.parse(raw)
    const data: PortalResponse = cached.data
    if (scope === cached.scope && publicView === cached.publicView && Date.now() - cached.ts <= CACHE_TTL &&
        data?.site && data.tenant && Array.isArray(data.categories) && data.isAuthenticated === !!auth.token &&
        (auth.token || !data.canEdit)) return data
  } catch { /* 缓存不可用时走网络。 */ }
  return null
}

// 门户允许匿名访问，失效令牌可能得到 200。续期后仅重试一次。
async function fetchPortal(auth: Auth, publicView: boolean, signal: AbortSignal) {
  const request = async () => (await http.get<PortalResponse>('/portal', {
    params: publicView ? { publicView: true } : {}, signal,
  })).data
  const token = auth.token
  const session = auth.sessionVersion
  let data = await request()
  signal.throwIfAborted()
  if (session !== auth.sessionVersion) throw new Error('会话已切换')
  if (token && !data.isAuthenticated && (token !== auth.token || await auth.renewSession())) {
    signal.throwIfAborted()
    if (session === auth.sessionVersion && auth.token) data = await request()
  }
  if (session !== auth.sessionVersion || data.isAuthenticated !== !!auth.token || (!auth.token && data.canEdit)) {
    throw new Error('无法确认登录状态')
  }
  return data
}

function matches(auth: Auth, publicView: boolean) {
  if (!flight || flight.session !== auth.sessionVersion || flight.publicView !== publicView) return false
  if (flight.completedAt && Date.now() - flight.completedAt >= 15000) return false
  return !flight.marker || localStorage.getItem(CACHE_KEY) === flight.marker
}

function startRequest(auth: Auth, publicView: boolean, kind: RequestState['kind']) {
  cancelRequest()
  const controller = new AbortController()
  const pending: RequestState = {
    version, session: auth.sessionVersion, publicView, controller, kind,
    promise: fetchPortal(auth, publicView, controller.signal),
  }
  // 预取结果尚未被页面消费时，也要响应后台和扩展对缓存键的删除。
  if (kind === 'prefetch') {
    try {
      const marker = JSON.stringify({ prefetch: Date.now() })
      localStorage.setItem(CACHE_KEY, marker)
      pending.marker = marker
    } catch { /* 存储不可用时仍可合并请求。 */ }
  }
  flight = pending
  return pending
}

/** 路由可直接 void 调用。保留已完成的预取供首屏消费，避免缓存回读引起二次请求。 */
export async function prefetchPortal(publicView?: boolean): Promise<void> {
  const auth = useAuthStore()
  const initial = version
  await auth.ensureSessionReady()
  const session = auth.sessionVersion
  const view = auth.isAuthenticated && (publicView ?? localStorage.getItem(VIEW_KEY) === 'true')
  if (initial !== version || matches(auth, view) || await readCache(auth, view)) return
  if (initial !== version || session !== auth.sessionVersion || auth.token !== localStorage.getItem(AUTH_TOKEN_KEY)) return
  const pending = startRequest(auth, view, 'prefetch')
  try {
    await pending.promise
    if (flight === pending && pending.kind === 'prefetch') {
      pending.completedAt = Date.now()
      setTimeout(() => {
        if (flight === pending && pending.kind === 'prefetch') cancelRequest()
      }, 15000)
    }
  } catch {
    if (flight === pending) flight = undefined
  }
}

// 接口只包含 JSON 值。遇到首个差异就停止，无需为比较序列化两棵书签树。
function equalData(a: unknown, b: unknown): boolean {
  if (a === b) return true
  if (!a || !b || typeof a !== 'object' || typeof b !== 'object' || Array.isArray(a) !== Array.isArray(b)) return false
  const keys = Object.keys(a)
  return keys.length === Object.keys(b).length &&
    keys.every(key => equalData(Reflect.get(a, key), Reflect.get(b, key)))
}

/** 管理一个门户页面的加载及后台同步。首次挂载由页面调用 loadPortal。 */
export function usePortalResource({ saving = ref(false), onApplied }: PortalOptions = {}) {
  const auth = useAuthStore()
  const portal = ref<PortalResponse | null>(null)
  const source = ref<Source | null>(null)
  const isPublicView = ref(localStorage.getItem(VIEW_KEY) === 'true')
  const loading = ref(false)
  const portalError = ref('')
  let disposed = false
  let started = false
  let revision = 0
  let lastSync = 0
  let syncPending = false
  let syncing = false

  function resetView() {
    revision++
    cancelRequest()
    portal.value = null
    source.value = null
    loading.value = syncing = syncPending = false
    lastSync = 0
    portalError.value = ''
  }

  // 切换账号立即移除旧数据。调用方主动刷新时复用其加载流程。
  watch(() => auth.sessionVersion, () => {
    if (!started) return
    resetView()
    isPublicView.value = false
    const current = revision
    queueMicrotask(() => {
      if (!disposed && revision === current) void loadPortal(true)
    })
  }, { flush: 'sync' })

  watch(isPublicView, view => {
    resetView()
    if (auth.token) localStorage.setItem(VIEW_KEY, String(view))
    else localStorage.removeItem(VIEW_KEY)
  }, { flush: 'sync' })

  /** 保存后或手动刷新时传 true，跳过缓存及先前的后台请求。 */
  async function loadPortal(forceRefresh = false): Promise<boolean> {
    return load(forceRefresh, false)
  }

  async function load(force: boolean, background: boolean): Promise<boolean> {
    if (disposed) return false
    const initial = revision
    if (background) syncing = true
    else loading.value = true
    await auth.ensureSessionReady()
    if (disposed || revision !== initial) return false
    if (!auth.token && isPublicView.value) isPublicView.value = false
    started = true
    const view = isPublicView.value
    const session = auth.sessionVersion
    const id = ++revision
    const current = () => !disposed && id === revision && session === auth.sessionVersion &&
      auth.token === localStorage.getItem(AUTH_TOKEN_KEY) && !(background && saving.value)
    loading.value = !background
    syncing = background
    if (!background) portalError.value = ''
    let fromCache = false
    let pending: RequestState | undefined
    try {
      const cached = !force && !matches(auth, view) ? await readCache(auth, view) : null
      if (!current()) return false
      let data: PortalResponse
      if (cached) {
        data = cached
        fromCache = true
      } else {
        const kind = background ? 'background' : 'foreground'
        if (matches(auth, view) && flight && (!force || flight.kind === kind)) {
          pending = flight
          pending.kind = kind
          pending.marker = undefined
        } else {
          pending = startRequest(auth, view, kind)
        }
        data = await pending.promise
        if (!current() || pending.version !== version) return false
        lastSync = Date.now()
        if (background && equalData(toRaw(portal.value), data) && localStorage.getItem(CACHE_KEY)) return true
        try {
          const scope = await cacheScope(auth.token)
          if (!current() || pending.version !== version) return false
          if (scope) localStorage.setItem(CACHE_KEY, JSON.stringify({ scope, publicView: view, ts: lastSync, data }))
        } catch { /* 配额不足时仍展示网络结果。 */ }
      }

      if (!current()) return false
      source.value = fromCache ? 'cache' : 'network'
      portal.value = data
      document.title = data.site.title
      portalError.value = ''
      onApplied?.(data, source.value)
      return true
    } catch (error) {
      if (current() && !background) {
        portalError.value = (isAxiosError(error) && error.response?.data?.message) || '导航暂时无法加载，请检查网络后重试。'
      }
      return false
    } finally {
      if (id === revision) {
        if (flight === pending) flight = undefined
        loading.value = syncing = false
        if (fromCache || syncPending) void syncPortalInBackground()
      }
    }
  }

  /** 聚合焦点、可见性与扩展通知，保存期间延迟处理扩展事件。 */
  async function syncPortalInBackground() {
    if (!started || disposed || loading.value || saving.value || syncing ||
        (!syncPending && (document.hidden || Date.now() - lastSync < 2000))) return
    syncPending = false
    lastSync = Date.now()
    await load(true, true)
  }

  function handleBookmarkSaved(event: Event) {
    event.preventDefault()
    syncPending = true
    void syncPortalInBackground()
  }

  function handleStorage(event: StorageEvent) {
    if (event.key === AUTH_TOKEN_KEY || event.key === null) void auth.restore()
  }

  watch(saving, busy => {
    if (!busy && syncPending) void syncPortalInBackground()
  })
  onMounted(() => {
    window.addEventListener('storage', handleStorage)
    window.addEventListener('nesthub-bookmark-saved', handleBookmarkSaved)
    window.addEventListener('focus', syncPortalInBackground)
    document.addEventListener('visibilitychange', syncPortalInBackground)
  })
  onBeforeUnmount(() => {
    disposed = true
    resetView()
    window.removeEventListener('storage', handleStorage)
    window.removeEventListener('nesthub-bookmark-saved', handleBookmarkSaved)
    window.removeEventListener('focus', syncPortalInBackground)
    document.removeEventListener('visibilitychange', syncPortalInBackground)
  })

  return { portal, source, isPublicView, loading, portalError, loadPortal, syncPortalInBackground }
}
