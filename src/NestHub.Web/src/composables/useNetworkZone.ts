import { computed, ref } from 'vue'

/** auto：自动探测主链；primary：始终主链；standby：始终备链（无备链时仍用主链）。 */
export type NetworkMode = 'auto' | 'primary' | 'standby'
export type NetworkChannel = 'primary' | 'standby'

export interface NetworkLinkLike {
  url: string
  standbyUrl?: string | null
}

export interface ResolvedNetworkLink {
  /** 实际应打开的地址。 */
  url: string
  /** 实际命中的通道。 */
  channel: NetworkChannel
  /** auto 模式下因主链不可达而自动改用备链。 */
  switched: boolean
}

const MODE_KEY = 'nesthub.network-mode'
const PROBE_CACHE_KEY = 'nesthub.network-probe'
const PROBE_TIMEOUT = 1500
const PROBE_TTL = 10 * 60 * 1000
export const networkModes: ReadonlyArray<{ mode: NetworkMode; label: string; short: string }> = [
  { mode: 'auto', label: '自动探测', short: '自动' },
  { mode: 'primary', label: '始终主链', short: '主链' },
  { mode: 'standby', label: '始终备链', short: '备链' },
]

type ProbeEntry = { ok: boolean; at: number }

function readMode(): NetworkMode {
  try {
    const saved = localStorage.getItem(MODE_KEY)
    return saved === 'primary' || saved === 'standby' ? saved : 'auto'
  } catch {
    return 'auto'
  }
}

function readProbeCache(): Record<string, ProbeEntry> {
  try {
    const parsed = JSON.parse(sessionStorage.getItem(PROBE_CACHE_KEY) || '{}')
    if (!parsed || typeof parsed !== 'object') return {}
    const now = Date.now()
    const result: Record<string, ProbeEntry> = {}
    for (const [origin, entry] of Object.entries(parsed as Record<string, ProbeEntry>)) {
      if (entry && typeof entry.ok === 'boolean' && now - entry.at < PROBE_TTL) result[origin] = entry
    }
    return result
  } catch {
    return {}
  }
}

// 模块级共享状态：同一页面内多个组件共用模式与探测结果。
const mode = ref<NetworkMode>(readMode())
const probes = ref<Record<string, ProbeEntry>>(readProbeCache())
/** 内存态按租户记录的内网探针命中状态，绝不覆盖 localStorage 长期偏好。 */
const intranetDetected = ref<Record<string, boolean>>({})
const inflight = new Map<string, Promise<boolean | null>>()

function persistProbes() {
  try {
    sessionStorage.setItem(PROBE_CACHE_KEY, JSON.stringify(probes.value))
  } catch {
    // 会话存储不可用时仅保留内存缓存。
  }
}

function originOf(url: string): string | null {
  try {
    const parsed = new URL(url, window.location.href)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? parsed.origin : null
  } catch {
    return null
  }
}

/** HTTPS 页面探测 HTTP 地址会被浏览器以混合内容拦截，结果不可信，视为未知。 */
function isUnprobeable(origin: string) {
  return window.location.protocol === 'https:' && origin.startsWith('http:')
}

/** 读取未过期的探测结果：true 可达、false 不可达、null 未知。 */
function cachedReachability(origin: string): boolean | null {
  const entry = probes.value[origin]
  if (!entry) return null
  if (Date.now() - entry.at >= PROBE_TTL) return null
  return entry.ok
}

/**
 * 探测 origin 是否可达（no-cors 请求，1.5s 超时），结果按 origin 缓存 10 分钟。
 * 无法可靠探测（混合内容、非 http 协议）时返回 null。
 */
function probeOrigin(origin: string): Promise<boolean | null> {
  const cached = cachedReachability(origin)
  if (cached !== null) return Promise.resolve(cached)
  if (isUnprobeable(origin)) return Promise.resolve(null)
  const pending = inflight.get(origin)
  if (pending) return pending

  const task = (async () => {
    const controller = new AbortController()
    const timer = window.setTimeout(() => controller.abort(), PROBE_TIMEOUT)
    let ok = false
    try {
      await fetch(origin, { mode: 'no-cors', cache: 'no-store', signal: controller.signal, credentials: 'omit' })
      ok = true
    } catch {
      ok = false
    } finally {
      window.clearTimeout(timer)
    }
    probes.value = { ...probes.value, [origin]: { ok, at: Date.now() } }
    persistProbes()
    return ok
  })().finally(() => inflight.delete(origin))
  inflight.set(origin, task)
  return task
}

/**
 * 内外网双链切换。模式持久化到 localStorage，探测结果缓存于 sessionStorage。
 */
export function useNetworkZone() {
  const modeMeta = computed(() => networkModes.find((item) => item.mode === mode.value) ?? networkModes[0])

  function setMode(next: NetworkMode) {
    mode.value = next
    try {
      localStorage.setItem(MODE_KEY, next)
    } catch {
      // 存储不可用时仅在当前页面生效。
    }
  }

  function cycleMode() {
    const index = networkModes.findIndex((item) => item.mode === mode.value)
    setMode(networkModes[(index + 1) % networkModes.length].mode)
    return mode.value
  }

  function setIntranetDetected(tenantId: string, detected: boolean) {
    if (!tenantId) return
    intranetDetected.value = { ...intranetDetected.value, [tenantId]: detected }
  }

  function clearIntranetDetected(tenantId?: string) {
    if (!tenantId) {
      intranetDetected.value = {}
      return
    }
    if (tenantId in intranetDetected.value) {
      const next = { ...intranetDetected.value }
      delete next[tenantId]
      intranetDetected.value = next
    }
  }

  /** 同步推断链接当前生效的通道（auto 模式下未探测时默认主链），用于徽标展示。 */
  function channelOf(link: NetworkLinkLike, tenantId?: string): NetworkChannel {
    if (!link.standbyUrl || mode.value === 'primary') return 'primary'
    if (mode.value === 'standby') return 'standby'
    if (tenantId && intranetDetected.value[tenantId]) return 'standby'
    const origin = originOf(link.url)
    return origin && cachedReachability(origin) === false ? 'standby' : 'primary'
  }

  /** 判断解析是否需要等待网络探测；不需要时可同步打开，避免弹窗拦截。 */
  function needsProbe(link: NetworkLinkLike, tenantId?: string) {
    if (!link.standbyUrl || mode.value !== 'auto') return false
    if (tenantId && intranetDetected.value[tenantId]) return false
    const origin = originOf(link.url)
    return Boolean(origin && !isUnprobeable(origin) && cachedReachability(origin) === null)
  }

  /** 解析链接实际打开地址。forceStandby 为 true 时直接使用备链（若存在）。 */
  async function resolve(link: NetworkLinkLike, forceStandby = false, tenantId?: string): Promise<ResolvedNetworkLink> {
    if (!link.standbyUrl) return { url: link.url, channel: 'primary', switched: false }
    if (forceStandby || mode.value === 'standby') return { url: link.standbyUrl, channel: 'standby', switched: false }
    if (mode.value === 'primary') return { url: link.url, channel: 'primary', switched: false }
    if (tenantId && intranetDetected.value[tenantId]) return { url: link.standbyUrl, channel: 'standby', switched: false }
    const origin = originOf(link.url)
    const reachable = origin ? await probeOrigin(origin) : null
    return reachable === false
      ? { url: link.standbyUrl, channel: 'standby', switched: true }
      : { url: link.url, channel: 'primary', switched: false }
  }

  /** 后台预探测一组含备链的链接主链（去重、限制并发），用于提前确定徽标状态。 */
  async function prefetch(links: NetworkLinkLike[], concurrency = 4) {
    if (mode.value !== 'auto') return
    const origins = [...new Set(
      links
        .filter((link) => link.standbyUrl)
        .map((link) => originOf(link.url))
        .filter((origin): origin is string => Boolean(origin) && cachedReachability(origin!) === null),
    )].slice(0, 24)
    let cursor = 0
    const worker = async () => {
      while (cursor < origins.length) await probeOrigin(origins[cursor++])
    }
    await Promise.all(Array.from({ length: Math.min(concurrency, origins.length) }, worker))
  }

  return {
    mode,
    modeMeta,
    intranetDetected,
    setMode,
    cycleMode,
    setIntranetDetected,
    clearIntranetDetected,
    channelOf,
    needsProbe,
    resolve,
    prefetch,
  }
}
