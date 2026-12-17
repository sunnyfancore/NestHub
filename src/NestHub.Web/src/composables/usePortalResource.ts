import { isHttpError } from '@/api/http'
import { onBeforeUnmount, onMounted, ref, toRaw, watch, type Ref } from 'vue'
import { fetchPortalConditional, type PortalFetchResult } from '@/api/portal'
import { AUTH_TOKEN_KEY, onSameIdentityRenewal, useAuthStore } from '@/stores/auth'
import type { PortalResponse } from '@/types/models'

const CACHE_KEY = 'nesthub-portal-cache'
const VIEW_KEY = 'nesthub.public-view'
const CACHE_TTL = 30 * 86400000
type Source = 'cache' | 'network'
type Auth = ReturnType<typeof useAuthStore>
interface PortalOptions {
  saving?: Ref<boolean>
  /** 隐私分类处于解锁态时暂停普通后台覆盖，并交由隐私通道刷新。 */
  privacyActive?: Ref<boolean>
  onPrivateBackgroundSync?: () => Promise<void>
  /** 数据已赋值，DOM 相关初始化需在回调中等待 nextTick。 */
  onApplied?: (data: PortalResponse, source: Source) => void
}

/** 本地缓存条目。字段顺序固定，续期迁移时只替换开头的 scope，无需重新解析整棵数据。 */
interface CacheEntry {
  scope: string
  publicView: boolean
  ts: number
  etag?: string | null
  data: PortalResponse
}

/** 条件请求的基准：304 时直接沿用这份已展示的数据。 */
interface KnownPortal {
  etag: string
  data: PortalResponse
}

interface PortalResult {
  data: PortalResponse
  etag: string | null
  notModified: boolean
}

interface RequestState {
  version: number
  session: number
  publicView: boolean
  controller: AbortController
  promise: Promise<PortalResult>
  kind: 'prefetch' | 'background' | 'foreground'
  marker?: string
  completedAt?: number
}

let version = 0
let flight: RequestState | undefined
let persistTicket = 0
let parsed: { raw: string; entry: CacheEntry | null } | undefined
let scopeMemo: { token: string; promise: Promise<string> } | undefined
let prefetching: Promise<void> | undefined
let prefetchGate: Promise<void> | undefined

function cancelRequest() {
  version++
  flight?.controller.abort()
  flight = undefined
}

let sha256Constants: { k: Uint32Array; h: Uint32Array } | undefined

// 按标准定义由前 64 个质数的立方根、前 8 个质数的平方根小数部分推导常量，仅在回退路径首次使用时计算。
function sha256Init() {
  if (sha256Constants) return sha256Constants
  const k = new Uint32Array(64)
  const h = new Uint32Array(8)
  for (let n = 2, found = 0; found < 64; n++) {
    let prime = true
    for (let d = 2; d * d <= n; d++) if (n % d === 0) { prime = false; break }
    if (!prime) continue
    const frac = (x: number) => (x - Math.floor(x)) * 0x100000000
    if (found < 8) h[found] = frac(Math.sqrt(n))
    k[found++] = frac(Math.cbrt(n))
  }
  return (sha256Constants = { k, h })
}

const ror = (x: number, n: number) => (x >>> n) | (x << (32 - n))

/** 纯 JS SHA-256，与 Web Crypto 输出一致。供局域网 HTTP 等非安全上下文生成令牌摘要。 */
function sha256(message: Uint8Array): Uint8Array {
  const length = message.length
  const words = new Uint32Array(((length + 72) >> 6) << 4)
  for (let i = 0; i < length; i++) words[i >> 2] |= message[i] << (24 - (i & 3) * 8)
  words[length >> 2] |= 0x80 << (24 - (length & 3) * 8)
  words[words.length - 2] = Math.floor(length / 0x20000000)
  words[words.length - 1] = (length * 8) >>> 0
  const { k, h: initial } = sha256Init()
  const hash = initial.slice()
  const w = new Uint32Array(64)
  for (let offset = 0; offset < words.length; offset += 16) {
    for (let t = 0; t < 64; t++) {
      if (t < 16) {
        w[t] = words[offset + t]
      } else {
        const x = w[t - 15]
        const y = w[t - 2]
        w[t] = w[t - 16] + (ror(x, 7) ^ ror(x, 18) ^ (x >>> 3)) + w[t - 7] + (ror(y, 17) ^ ror(y, 19) ^ (y >>> 10))
      }
    }
    let a = hash[0], b = hash[1], c = hash[2], d = hash[3], e = hash[4], f = hash[5], g = hash[6], h = hash[7]
    for (let t = 0; t < 64; t++) {
      const t1 = (h + (ror(e, 6) ^ ror(e, 11) ^ ror(e, 25)) + ((e & f) ^ (~e & g)) + k[t] + w[t]) >>> 0
      const t2 = ((ror(a, 2) ^ ror(a, 13) ^ ror(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) >>> 0
      h = g; g = f; f = e; e = (d + t1) >>> 0
      d = c; c = b; b = a; a = (t1 + t2) >>> 0
    }
    hash[0] += a; hash[1] += b; hash[2] += c; hash[3] += d
    hash[4] += e; hash[5] += f; hash[6] += g; hash[7] += h
  }
  const out = new Uint8Array(32)
  hash.forEach((value, i) => {
    out[i * 4] = value >>> 24
    out[i * 4 + 1] = value >>> 16
    out[i * 4 + 2] = value >>> 8
    out[i * 4 + 3] = value
  })
  return out
}

async function digestToken(token: string) {
  const bytes = new TextEncoder().encode(token)
  let digest: Uint8Array
  try {
    digest = globalThis.crypto?.subtle ? new Uint8Array(await crypto.subtle.digest('SHA-256', bytes)) : sha256(bytes)
  } catch {
    digest = sha256(bytes)
  }
  return btoa(String.fromCharCode(...digest))
}

// 仅保存令牌摘要，绝不保存原始令牌。同一令牌的摘要在预取与页面挂载之间复用。
function cacheScope(token: string | null): Promise<string> {
  if (!token) return Promise.resolve('guest')
  if (scopeMemo?.token !== token) scopeMemo = { token, promise: digestToken(token) }
  return scopeMemo.promise
}

// 以原始字符串为键记忆解析结果，避免预取与首屏挂载重复 JSON.parse；缓存被删除或改写时自然失效。
function parseEntry(raw: string): CacheEntry | null {
  if (parsed?.raw === raw) return parsed.entry
  let entry: CacheEntry | null = null
  try { entry = JSON.parse(raw) } catch { /* 损坏的缓存视为未命中。 */ }
  parsed = { raw, entry }
  return entry
}

/** consume 为 true 时由页面独占解析结果，后续读取重新解析，避免已展示对象被原地修改后再次复用。 */
async function readCache(auth: Auth, publicView: boolean, consume = false): Promise<CacheEntry | null> {
  try {
    if (auth.token && auth.expiresAtUtc && Date.parse(auth.expiresAtUtc) <= Date.now()) return null
    const scope = await cacheScope(auth.token)
    const raw = localStorage.getItem(CACHE_KEY)
    if (!raw) return null
    const cached = parseEntry(raw)
    if (consume) parsed = undefined
    const data = cached?.data
    if (cached && scope === cached.scope && publicView === cached.publicView && Date.now() - cached.ts <= CACHE_TTL &&
        data?.site && data.tenant && Array.isArray(data.categories) && data.isAuthenticated === !!auth.token &&
        (auth.token || !data.canEdit)) return cached
  } catch { /* 缓存不可用时走网络。 */ }
  return null
}

function whenIdle(task: () => void) {
  if (typeof window.requestIdleCallback === 'function') window.requestIdleCallback(task, { timeout: 1000 })
  else setTimeout(task, 0)
}

/** 网络数据先渲染，空闲时再序列化写入本地缓存。会话切换或新的预取会作废尚未执行的写入；绝不持久化隐私解锁快照。 */
function schedulePersist(auth: Auth, session: number, publicView: boolean, ts: number, etag: string | null, data: PortalResponse) {
  if (data.privacyUnlocked) return
  const ticket = ++persistTicket
  whenIdle(async () => {
    try {
      let token: string | null
      let scope: string
      do {
        token = auth.token
        scope = await cacheScope(token)
      } while (token !== auth.token)
      if (ticket !== persistTicket || session !== auth.sessionVersion || token !== localStorage.getItem(AUTH_TOKEN_KEY)) return
      const entry: CacheEntry = { scope, publicView, ts, etag, data }
      localStorage.setItem(CACHE_KEY, JSON.stringify(entry))
      parsed = undefined
    } catch { /* 配额不足时仅放弃缓存。 */ }
  })
}

// 同一身份续期后把缓存从旧令牌摘要迁移到新令牌摘要，避免下次启动缓存失配；仅替换 JSON 开头的 scope 字段。
onSameIdentityRenewal((previous, next) => {
  void Promise.all([cacheScope(previous), cacheScope(next)]).then(([from, to]) => {
    const raw = localStorage.getItem(CACHE_KEY)
    const prefix = `{"scope":${JSON.stringify(from)},`
    if (!raw?.startsWith(prefix)) return
    localStorage.setItem(CACHE_KEY, `{"scope":${JSON.stringify(to)},${raw.slice(prefix.length)}`)
    parsed = undefined
  }).catch(() => {})
})

// 门户允许匿名访问，失效令牌可能得到 200。续期后仅重试一次。传入 known 时发送条件请求。
async function fetchPortal(auth: Auth, publicView: boolean, signal: AbortSignal, known?: KnownPortal): Promise<PortalResult> {
  const request = () => fetchPortalConditional(publicView, { etag: known?.etag, signal })
  const resolve = (result: PortalFetchResult): PortalResult => {
    if (!result.notModified) return { data: result.data, etag: result.etag, notModified: false }
    if (!known) throw new Error('门户返回了意外的 304')
    return { data: known.data, etag: result.etag ?? known.etag, notModified: true }
  }
  const token = auth.token
  const session = auth.sessionVersion
  let result = resolve(await request())
  signal.throwIfAborted()
  if (session !== auth.sessionVersion) throw new Error('会话已切换')
  if (token && !result.data.isAuthenticated && (token !== auth.token || await auth.renewSession())) {
    signal.throwIfAborted()
    if (session === auth.sessionVersion && auth.token) result = resolve(await request())
  }
  const data = result.data
  if (session !== auth.sessionVersion || data.isAuthenticated !== !!auth.token || (!auth.token && data.canEdit)) {
    throw new Error('无法确认登录状态')
  }
  return result
}

function matches(auth: Auth, publicView: boolean) {
  if (!flight || flight.session !== auth.sessionVersion || flight.publicView !== publicView) return false
  if (flight.completedAt && Date.now() - flight.completedAt >= 15000) return false
  return !flight.marker || localStorage.getItem(CACHE_KEY) === flight.marker
}

function startRequest(auth: Auth, publicView: boolean, kind: RequestState['kind'], known?: KnownPortal) {
  cancelRequest()
  const controller = new AbortController()
  const pending: RequestState = {
    version, session: auth.sessionVersion, publicView, controller, kind,
    promise: fetchPortal(auth, publicView, controller.signal, known),
  }
  // 预取结果尚未被页面消费时，也要响应后台和扩展对缓存键的删除。
  if (kind === 'prefetch') {
    persistTicket++
    try {
      const marker = JSON.stringify({ prefetch: Date.now() })
      localStorage.setItem(CACHE_KEY, marker)
      pending.marker = marker
    } catch { /* 存储不可用时仍可合并请求。 */ }
  }
  flight = pending
  return pending
}

function readInitialPublicView(): boolean {
  if (typeof window !== 'undefined') {
    const q = new URLSearchParams(window.location.search).get('view')
    if (q === 'public') return true
    if (q === 'personal') return false
  }
  return localStorage.getItem(VIEW_KEY) === 'true'
}

// 判断缓存是否命中；未命中时发起预取。返回发起的请求，命中缓存或被取代时返回 undefined。
async function decidePrefetch(publicView?: boolean): Promise<RequestState | undefined> {
  const auth = useAuthStore()
  const initial = version
  await auth.ensureSessionReady()
  const session = auth.sessionVersion
  const view = auth.isAuthenticated && (publicView ?? readInitialPublicView())
  if (initial !== version || matches(auth, view) || await readCache(auth, view)) return undefined
  if (initial !== version || session !== auth.sessionVersion || auth.token !== localStorage.getItem(AUTH_TOKEN_KEY)) return undefined
  return startRequest(auth, view, 'prefetch')
}

/**
 * 入口与路由均可直接 void 调用，并发调用合并为一次。
 * 保留已完成的预取供首屏消费，避免缓存回读引起二次请求。
 */
export function prefetchPortal(publicView?: boolean): Promise<void> {
  if (prefetching) return prefetching
  let open!: () => void
  const gate = new Promise<void>(resolve => { open = resolve })
  prefetchGate = gate
  const run = (async () => {
    let pending: RequestState | undefined
    try {
      pending = await decidePrefetch(publicView)
    } catch {
      pending = undefined
    } finally {
      if (prefetchGate === gate) prefetchGate = undefined
      open()
    }
    if (!pending) return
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
  })()
  prefetching = run
  void run.finally(() => {
    if (prefetching === run) prefetching = undefined
  })
  return run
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
export function usePortalResource({ saving = ref(false), privacyActive, onPrivateBackgroundSync, onApplied }: PortalOptions = {}) {
  const auth = useAuthStore()
  const portal = ref<PortalResponse | null>(null)
  const source = ref<Source | null>(null)
  const isPublicView = ref(readInitialPublicView())
  const loading = ref(false)
  const portalError = ref('')
  let disposed = false
  let started = false
  let revision = 0
  let lastSync = 0
  let syncPending = false
  let syncing = false
  /** 当前展示数据对应的服务端 ETag，随会话或视图切换清空。 */
  let etag: string | null = null

  function resetView() {
    revision++
    cancelRequest()
    portal.value = null
    source.value = null
    loading.value = syncing = syncPending = false
    lastSync = 0
    etag = null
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

  function cancelPending() {
    revision++
    cancelRequest()
    loading.value = syncing = syncPending = false
  }

  /** 保存后或手动刷新时传 true，跳过缓存及先前的后台请求。 */
  async function loadPortal(forceRefresh = false): Promise<boolean> {
    return load(forceRefresh, false)
  }

  // 仅后台重新验证且本地缓存仍在时发送 If-None-Match；缓存被其他模块删除说明数据可能已在本地失效。
  function revalidationBase(): KnownPortal | undefined {
    const data = toRaw(portal.value)
    if (!etag || !data || !localStorage.getItem(CACHE_KEY)) return undefined
    return { etag, data }
  }

  async function load(force: boolean, background: boolean): Promise<boolean> {
    if (disposed) return false
    const initial = revision
    if (background) syncing = true
    else loading.value = true
    await auth.ensureSessionReady()
    // 入口或路由已发起预取时，等待其完成缓存判断，复用同一次解析与请求。
    if (prefetchGate) await prefetchGate
    if (disposed || revision !== initial) return false
    if (!auth.token && isPublicView.value) isPublicView.value = false
    started = true
    const view = isPublicView.value
    const session = auth.sessionVersion
    const id = ++revision
    const current = () => !disposed && id === revision && session === auth.sessionVersion &&
      auth.token === localStorage.getItem(AUTH_TOKEN_KEY) && !(background && saving.value) && !privacyActive?.value
    loading.value = !background
    syncing = background
    if (!background) portalError.value = ''
    let fromCache = false
    let pending: RequestState | undefined
    try {
      const cached = !force && !matches(auth, view) ? await readCache(auth, view, true) : null
      if (!current()) return false
      let data: PortalResponse
      if (cached) {
        data = cached.data
        etag = cached.etag ?? null
        fromCache = true
      } else {
        const kind = background ? 'background' : 'foreground'
        if (matches(auth, view) && flight && (!force || flight.kind === kind)) {
          pending = flight
          pending.kind = kind
          pending.marker = undefined
        } else {
          pending = startRequest(auth, view, kind, background ? revalidationBase() : undefined)
        }
        const result = await pending.promise
        if (!current() || pending.version !== version) return false
        lastSync = Date.now()
        const previousEtag = etag
        etag = result.etag
        // 304：当前数据仍是最新，不触发任何响应式更新。
        if (result.notModified && background) return true
        data = result.data
        if (!result.notModified) {
          const shown = toRaw(portal.value)
          if (background && shown && equalData(shown, data) && localStorage.getItem(CACHE_KEY)) {
            // 内容未变但缓存缺少或持有旧 ETag 时补写，便于下次走 304。
            if (etag && etag !== previousEtag) schedulePersist(auth, session, view, lastSync, etag, shown)
            return true
          }
          schedulePersist(auth, session, view, lastSync, etag, data)
        }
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
        portalError.value = (isHttpError(error) && error.response?.data?.message) || '导航暂时无法加载，请检查网络后重试。'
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

  /** 聚合焦点、可见性与扩展通知，保存期间延迟处理扩展事件；隐私解锁期间改走隐私通道刷新，避免普通快照覆盖私密视图。 */
  async function syncPortalInBackground() {
    if (!started || disposed || loading.value || saving.value || syncing ||
        (!syncPending && (document.hidden || Date.now() - lastSync < 2000))) return
    syncPending = false
    lastSync = Date.now()
    if (privacyActive?.value) {
      if (onPrivateBackgroundSync) await onPrivateBackgroundSync()
      return
    }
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

  return { portal, source, isPublicView, loading, portalError, loadPortal, syncPortalInBackground, cancelPending }
}
