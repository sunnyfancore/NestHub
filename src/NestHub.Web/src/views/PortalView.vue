<script setup lang="ts">
import '@/styles/portal/index.css'
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { createCategory, deleteCategory, sortCategories, updateCategory } from '@/api/categories'
import { createLink, deleteLink, sortLinks, updateLink } from '@/api/links'
import { clickPortalLink, getBingWallpaper, getPortal, probePortalLinks, searchPortal } from '@/api/portal'
import { updateSearchEngine } from '@/api/site'
import ConfiguredIcon from '@/components/icons/ConfiguredIcon.vue'
import UiIcon from '@/components/icons/UiIcon.vue'
import type { PaletteCommand, PaletteLinkEntry } from '@/components/portal/commandPaletteTypes'
import PortalSiteIcon from '@/components/portal/PortalSiteIcon.vue'
import PortalSkeleton from '@/components/portal/PortalSkeleton.vue'
import { safeIconSource } from '@/components/portal/siteIcons'
import { useClock } from '@/composables/useClock'
import { networkModes, useNetworkZone } from '@/composables/useNetworkZone'
import { ensureFontAwesome, portalHasConfiguredFaIcons } from '@/composables/useFontAwesome'
import { usePortalFeedback } from '@/composables/usePortalFeedback'
import { usePortalResource } from '@/composables/usePortalResource'
import { usePortalTheme } from '@/composables/usePortalTheme'
import { usePwaStatus } from '@/composables/usePwaStatus'
import { useSidebarKeyboard } from '@/composables/useSidebarKeyboard'
import { heatScore } from '@/lib/linkHeat'
import type { IndexedLink } from '@/lib/pinyin'
import { notifyPortalDataChanged } from '@/lib/portalEvents'
import { sanitizeHtml } from '@/lib/sanitizeHtml'
import { useAuthStore } from '@/stores/auth'
import { themeOptions } from '@/themes/registry'
import type {
  PortalCategory,
  PortalLink,
  PortalResponse,
  PortalSearchResult,
  SavePortalCategoryRequest,
  SavePortalLinkRequest,
} from '@/types/models'

const CommandPalette = defineAsyncComponent(() => import('@/components/portal/CommandPalette.vue'))
const DesktopWidgets = defineAsyncComponent(() => import('@/components/portal/DesktopWidgets.vue'))
const LoginDialog = defineAsyncComponent(() => import('@/components/portal/LoginDialog.vue'))
const PortalCategoryDialog = defineAsyncComponent(() => import('@/components/portal/PortalCategoryDialog.vue'))
const PortalLinkDialog = defineAsyncComponent(() => import('@/components/portal/PortalLinkDialog.vue'))
const PortalQrDialog = defineAsyncComponent(() => import('@/components/portal/PortalQrDialog.vue'))
const PrivacyUnlockDialog = defineAsyncComponent(() => import('@/components/portal/PrivacyUnlockDialog.vue'))
const PublicSubmitDialog = defineAsyncComponent(() => import('@/components/portal/PublicSubmitDialog.vue'))

type SearchEngineOption = { label: string; value: string; urlTemplate: string }

const PUBLIC_TENANT_ID = '00000000-0000-0000-0000-000000000001'
const SEARCH_ENGINE_KEY = 'nesthub-search-engine'
const WORKSPACE_VIEW_KEY = 'nesthub.workspace-view'
const workspaceViews = [
  { mode: 'card', label: '卡片' },
  { mode: 'tile', label: '磁贴' },
  { mode: 'list', label: '列表' },
] as const
type WorkspaceViewMode = typeof workspaceViews[number]['mode']

const LINK_SORT_KEY = 'nesthub.link-sort'
const FREQUENT_COLLAPSED_KEY = 'nesthub.frequent-collapsed'
const TAGS_COLLAPSED_KEY = 'nesthub.tags-collapsed'
type LinkSortMode = 'default' | 'hot'
/** 系统分享或 PWA 快捷方式预填到新建链接弹窗的内容。 */
type LaunchLinkPrefill = { url: string; title: string }

function readStorage(key: string) {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function writeStorage(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // 存储不可用时仅在当前页面生效。
  }
}

function readWorkspaceView(): WorkspaceViewMode {
  try {
    const saved = localStorage.getItem(WORKSPACE_VIEW_KEY)
    return workspaceViews.find(({ mode }) => mode === saved)?.mode ?? 'card'
  } catch {
    return 'card'
  }
}

const router = useRouter()
const authStore = useAuthStore()
const { timeText, dateText, greeting } = useClock()
const { isOffline, updateReady, reloadForUpdate } = usePwaStatus()
const { notifySuccess, notifyError, notifyWarning, notifyInfo, confirmDanger } = usePortalFeedback()
const network = useNetworkZone()

const saving = ref(false)
const refreshing = ref(false)
const motionPaused = ref(document.hidden)
const decorReady = ref(false)
const logoFailed = ref(false)
const scrolledDown = ref(false)
const searchKeyword = ref('')
const searchEngine = ref<string>('google')
const searchEngineMenuVisible = ref(false)
const createMenuVisible = ref(false)
const searchSuggestionIndex = ref(-1)
const searchSuggestions = ref<PortalSearchResult[]>([])
const searchSuggestionsVisible = ref(false)
const expandedMenu = ref<Record<string, boolean>>({})
const activeChildTabs = ref<Record<string, string>>({})
const mobileSidebarOpen = ref(false)
const selectedTopCategoryId = ref('')
const dockCategoryId = ref('')
const selectedTag = ref('')
const workspaceViewMode = ref<WorkspaceViewMode>(readWorkspaceView())
const activeSectionId = ref('')
const paletteVisible = ref(false)
const paletteLoaded = ref(false)
const paletteRef = ref<{ setQuery: (value: string) => void } | null>(null)
const pendingPaletteQuery = ref('')

type PinyinModule = typeof import('@/lib/pinyin')
const pinyinModule = shallowRef<PinyinModule | null>(null)
let pinyinModulePromise: Promise<PinyinModule> | null = null

function ensurePinyinModule(): Promise<PinyinModule> {
  if (pinyinModule.value) return Promise.resolve(pinyinModule.value)
  if (!pinyinModulePromise) {
    pinyinModulePromise = import('@/lib/pinyin')
      .then((mod) => {
        pinyinModule.value = mod
        return mod
      })
      .catch((error) => {
        pinyinModulePromise = null
        throw error
      })
  }
  return pinyinModulePromise
}

watch(paletteRef, (instance) => {
  if (instance && pendingPaletteQuery.value) {
    const q = pendingPaletteQuery.value
    pendingPaletteQuery.value = ''
    void nextTick(() => instance.setQuery(q))
  }
})
const linkSortMode = ref<LinkSortMode>(readStorage(LINK_SORT_KEY) === 'hot' ? 'hot' : 'default')
const frequentCollapsed = ref(readStorage(FREQUENT_COLLAPSED_KEY) === '1')
const tagsCollapsed = ref(readStorage(TAGS_COLLAPSED_KEY) === '1')

watch(linkSortMode, (mode) => {
  writeStorage(LINK_SORT_KEY, mode)
  // 热度排序时链接顺序不代表手动排序，需重建拖拽实例以禁用链接拖拽。
  void nextTick(() => {
    if (!portalDisposed && portal.value?.canEdit) void initializeSortables()
  })
})
watch(frequentCollapsed, (collapsed) => writeStorage(FREQUENT_COLLAPSED_KEY, collapsed ? '1' : '0'))
watch(tagsCollapsed, (collapsed) => writeStorage(TAGS_COLLAPSED_KEY, collapsed ? '1' : '0'))

watch(workspaceViewMode, (mode) => {
  try {
    localStorage.setItem(WORKSPACE_VIEW_KEY, mode)
  } catch {
    // 存储不可用时仍可切换当前页面的视图。
  }
})

const searchInputRef = ref<HTMLInputElement | null>(null)
const searchSuggestRef = ref<HTMLElement | null>(null)
const sidebarRef = ref<HTMLElement | null>(null)
useSidebarKeyboard(mobileSidebarOpen, sidebarRef, 1160)

const categoryDialogVisible = ref(false)
const linkDialogVisible = ref(false)
const loginDialogVisible = ref(false)
const qrDialogVisible = ref(false)
const privacyDialogVisible = ref(false)
const submitDialogVisible = ref(false)
/** 隐私分类解锁令牌：仅驻留内存，绝不写入 localStorage 或缓存。 */
const privacyToken = ref('')
const privacyActive = computed(() => Boolean(privacyToken.value))
let privacyExpiryTimer = 0
const bingWallpaperUrl = ref('')
const probingLinks = ref(false)
let bingWallpaperPromise: Promise<void> | null = null
let probedIntranetKey = ''
let privacyReloadSeq = 0

const editingCategory = ref<PortalCategory | null>(null)
const editingLink = ref<PortalLink | null>(null)
const defaultParentId = ref<string | null>(null)
const defaultCategoryId = ref<string | null>(null)
const linkPrefill = ref<LaunchLinkPrefill | null>(null)
const currentQrLink = ref<PortalLink | null>(null)

const contextMenu = ref<{
  visible: boolean
  x: number
  y: number
  link: PortalLink | null
}>({
  visible: false,
  x: 0,
  y: 0,
  link: null,
})

const categoryContextMenu = ref<{
  visible: boolean
  x: number
  y: number
  category: PortalCategory | null
}>({
  visible: false,
  x: 0,
  y: 0,
  category: null,
})

const linkMenuRef = ref<HTMLElement | null>(null)
const categoryMenuRef = ref<HTMLElement | null>(null)
const linkMenuSize = ref({ width: 180, height: 280 })
const categoryMenuSize = ref({ width: 180, height: 200 })

const rootSectionContainerRef = ref<HTMLElement | null>(null)
const mainScrollRef = ref<HTMLElement | null>(null)
const childSectionContainerRefs = ref<Record<string, HTMLElement | null>>({})
const linkContainerRefs = ref<Record<string, HTMLElement | null>>({})
const sidebarNavRef = ref<HTMLElement | null>(null)
const sidebarChildrenRefs = ref<Record<string, HTMLElement | null>>({})

const sortables: Array<{ destroy(): void }> = []
let sortableGeneration = 0
let portalDisposed = false
let decorFrame = 0
let cachedSections: HTMLElement[] = []
let activeSectionFrame = 0

const {
  portal,
  isPublicView,
  loading,
  portalError,
  loadPortal,
  cancelPending,
} = usePortalResource({
  saving,
  privacyActive,
  async onPrivateBackgroundSync() {
    await reloadPortalData(true)
  },
  onApplied(data: PortalResponse) {
    initSearchEngine(data)
    initExpandedMenu(data)
    if (portalHasConfiguredFaIcons(data)) {
      void ensureFontAwesome().catch(() => {})
    }
    void nextTick(() => {
      if (portalDisposed) return
      setupSectionObserver()
      scheduleSortables()
    })
  },
})

// 缓存命中或局域网快速响应时不闪现骨架屏，仅在加载超过 120ms 后显示。
const skeletonVisible = ref(false)
let skeletonTimer = 0
watch(
  () => loading.value && !portal.value,
  (waiting) => {
    window.clearTimeout(skeletonTimer)
    skeletonTimer = 0
    if (!waiting) {
      skeletonVisible.value = false
      return
    }
    skeletonTimer = window.setTimeout(() => {
      skeletonTimer = 0
      skeletonVisible.value = true
    }, 120)
  },
  { immediate: true },
)

let sortableFrame = 0
// 首帧绘制后再加载 sortablejs 并绑定拖拽，避免阻塞首屏；只读访客不会触发加载。
function scheduleSortables() {
  if (!portal.value?.canEdit) {
    // 立即销毁旧实例；无编辑权限时 initializeSortables 不会加载 sortablejs。
    void initializeSortables()
    return
  }
  if (sortableFrame) return
  sortableFrame = window.requestAnimationFrame(() => {
    const run = () => {
      sortableFrame = 0
      if (!portalDisposed) void initializeSortables()
    }
    if (typeof window.requestIdleCallback === 'function') window.requestIdleCallback(run, { timeout: 500 })
    else window.setTimeout(run, 0)
  })
}

const {
  activeTheme,
  themeDef,
  navigationLayout,
  viewportWidth,
  isDark,
  isDarkLocked,
  toggleDarkMode,
} = usePortalTheme(portal)

watch(
  [() => authStore.sessionVersion, isPublicView],
  () => {
    ++privacyReloadSeq
    clearPrivacyExpiryTimer()
    privacyToken.value = ''
    privacyDialogVisible.value = false
    submitDialogVisible.value = false
    probedIntranetKey = ''
    network.clearIntranetDetected()
    closeAllPopovers()
    mobileSidebarOpen.value = false
    qrDialogVisible.value = false
    currentQrLink.value = null
    linkDialogVisible.value = false
    categoryDialogVisible.value = false
    loginDialogVisible.value = false
    editingLink.value = null
    editingCategory.value = null
    defaultParentId.value = null
    defaultCategoryId.value = null
    expandedMenu.value = {}
    activeChildTabs.value = {}
    selectedTopCategoryId.value = ''
    dockCategoryId.value = ''
    selectedTag.value = ''
    activeSectionId.value = ''
    scrollTarget = null
    destroySortables()
    searchKeyword.value = ''
    searchSuggestions.value = []
    paletteVisible.value = false
  },
)

watch(
  () => [portal.value?.tenant.id, portal.value?.site.logoUrl],
  () => {
    logoFailed.value = false
  },
)

// 打开时由 useSidebarKeyboard 聚焦抽屉。关闭后等待主区域解除 inert。
const hasDesktopSidebar = computed(() =>
  navigationLayout.value === 'workspace' || navigationLayout.value === 'classic',
)

watch(mobileSidebarOpen, (open) => {
  if (open) {
    closeAllPopovers()
    if (!hasDesktopSidebar.value && portal.value?.canEdit) void initializeSortables()
  } else if (viewportWidth.value <= 1160) {
    mainScrollRef.value?.querySelector<HTMLButtonElement>('.portal-hamburger')?.focus({ preventScroll: true })
  }
}, { flush: 'post' })

watch(
  () => viewportWidth.value <= 1160,
  () => {
    mobileSidebarOpen.value = false
  },
)

function handleMotionVisibility() {
  motionPaused.value = document.hidden
}

function handleViewportResize() {
  closeContextMenu()
  closeCategoryContextMenu()
}

function menuPosition(x: number, y: number, size: { width: number; height: number }) {
  return {
    left: `${Math.max(8, Math.min(x, window.innerWidth - size.width - 8))}px`,
    top: `${Math.max(8, Math.min(y, window.innerHeight - size.height - 8))}px`,
  }
}

const contextMenuStyle = computed(() =>
  menuPosition(contextMenu.value.x, contextMenu.value.y, linkMenuSize.value),
)
const categoryContextMenuStyle = computed(() =>
  menuPosition(categoryContextMenu.value.x, categoryContextMenu.value.y, categoryMenuSize.value),
)

const builtInSearchEngines: SearchEngineOption[] = [
  { label: 'Google', value: 'google', urlTemplate: 'https://www.google.com/search?q={q}' },
  { label: '百度', value: 'baidu', urlTemplate: 'https://www.baidu.com/s?wd={q}' },
  { label: 'Bing', value: 'bing', urlTemplate: 'https://cn.bing.com/search?q={q}' },
  { label: 'GitHub', value: 'github', urlTemplate: 'https://github.com/search?q={q}' },
  { label: '知乎', value: 'zhihu', urlTemplate: 'https://www.zhihu.com/search?type=content&q={q}' },
  { label: '头条', value: 'toutiao', urlTemplate: 'https://so.toutiao.com/search?keyword={q}' },
  { label: '搜狗', value: 'sogou', urlTemplate: 'https://www.sogou.com/web?query={q}' },
  { label: '360', value: 'so360', urlTemplate: 'https://www.so.com/s?q={q}' },
]

const searchEngines = computed<SearchEngineOption[]>(() => {
  const custom = (portal.value?.site.customSearchEngines ?? [])
    .filter((item) => item?.id && item?.name && item?.urlTemplate)
    .map((item) => ({ label: item.name, value: item.id, urlTemplate: item.urlTemplate }))
  return [...builtInSearchEngines, ...custom]
})

const currentSearchEngineLabel = computed(() =>
  searchEngines.value.find((item) => item.value === searchEngine.value)?.label || 'Google',
)

const categoryParents = computed(() =>
  (portal.value?.editor?.categoryOptions || []).filter((item) => item.level === 1),
)

const categoryOptions = computed(() => portal.value?.editor?.categoryOptions || [])

const footerHtml = computed(() => sanitizeHtml(portal.value?.site.footerText || ''))

const wallpaperMode = computed(() => portal.value?.site.wallpaperMode || 'none')
const wallpaperSrc = computed(() => {
  if (wallpaperMode.value === 'bing') return bingWallpaperUrl.value ? (safeIconSource(bingWallpaperUrl.value) || '') : ''
  if (wallpaperMode.value === 'custom') {
    const raw = portal.value?.site.wallpaperUrl
    return raw ? (safeIconSource(raw) || '') : ''
  }
  return ''
})
const wallpaperStyle = computed(() => {
  if (!wallpaperSrc.value) return {}
  const blur = Math.max(0, Math.min(30, Number(portal.value?.site.wallpaperBlur ?? 0)))
  const overlay = Math.max(0, Math.min(85, Number(portal.value?.site.wallpaperOverlay ?? 30))) / 100
  return {
    '--nh-wp-blur': `${blur}px`,
    '--nh-wp-overlay': String(overlay),
  } as Record<string, string>
})

watch(
  wallpaperMode,
  (mode) => {
    if (mode !== 'bing' || bingWallpaperUrl.value || bingWallpaperPromise) return
    bingWallpaperPromise = getBingWallpaper()
      .then((res) => {
        if (res?.url) bingWallpaperUrl.value = res.url
      })
      .catch(() => {})
      .finally(() => {
        bingWallpaperPromise = null
      })
  },
  { immediate: true },
)

// 内外网自动探测切换：仅在站点开启且当前处于 auto 模式时单次 400ms 轻量探测，仅影响当前租户内存态，不覆盖持久化偏好。
watch(
  () => [portal.value?.tenant.id, portal.value?.site.intranetAutoSwitch, portal.value?.site.intranetProbeUrl] as const,
  ([tenantId, enabled, probeUrl]) => {
    if (!tenantId || !enabled || !probeUrl || network.mode.value !== 'auto') return
    const key = `${authStore.sessionVersion}|${tenantId}|${probeUrl}`
    if (probedIntranetKey === key) return
    let parsed: URL
    try {
      parsed = new URL(probeUrl)
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return
    } catch {
      return
    }
    if (window.location.protocol === 'https:' && parsed.protocol === 'http:') return
    probedIntranetKey = key
    const expectedSession = authStore.sessionVersion
    const expectedView = isPublicView.value
    const controller = new AbortController()
    const timer = window.setTimeout(() => controller.abort(), 400)
    void fetch(parsed.href, { mode: 'no-cors', cache: 'no-store', credentials: 'omit', signal: controller.signal })
      .then(() => {
        if (
          !portalDisposed &&
          network.mode.value === 'auto' &&
          authStore.sessionVersion === expectedSession &&
          isPublicView.value === expectedView &&
          portal.value?.tenant.id === tenantId
        ) {
          network.setIntranetDetected(tenantId, true)
          void notifyInfo('已探测到内网环境，本次访问将优先使用备用内网链')
        }
      })
      .catch(() => {
        // 探测超时或不可达：保持默认自动模式（走主链）。
      })
      .finally(() => {
        window.clearTimeout(timer)
      })
  },
  { immediate: true },
)

const monitoredLinkIds = computed(() =>
  linkEntries.value.filter(({ link }) => Boolean(link.monitorEnabled)).map(({ link }) => link.id),
)

function latencyBadgeMeta(link: PortalLink): { status: 'ok' | 'redirect' | 'broken' | 'timeout' | 'idle'; text: string; title: string } | null {
  if (!link.monitorEnabled) return null
  if (link.checkStatus === 1) {
    const ms = typeof link.lastLatencyMs === 'number' && link.lastLatencyMs > 0 ? `${link.lastLatencyMs}ms` : '在线'
    return { status: 'ok', text: ms, title: `在线 · 延迟 ${ms}` }
  }
  if (link.checkStatus === 2) {
    const ms = typeof link.lastLatencyMs === 'number' && link.lastLatencyMs > 0 ? `${link.lastLatencyMs}ms` : '跳转'
    return { status: 'redirect', text: ms, title: `重定向可达 · ${ms}` }
  }
  if (link.checkStatus === 3) {
    return { status: 'broken', text: '离线', title: '最近探测不可达' }
  }
  if (link.checkStatus === 4) {
    return { status: 'timeout', text: '超时', title: '内网或响应超时' }
  }
  return { status: 'idle', text: '监控', title: '已开启实时延迟监控，点击顶栏测速更新' }
}

async function probeMonitoredLinks() {
  const ids = monitoredLinkIds.value
  if (!ids.length || probingLinks.value) return
  probingLinks.value = true
  try {
    let okCount = 0
    for (let i = 0; i < ids.length; i += 20) {
      const chunk = ids.slice(i, i + 20)
      const results = await probePortalLinks(chunk, isPublicView.value, privacyToken.value || undefined)
      if (portalDisposed) return
      for (const item of results) {
        updateLocalLink(item.id, (target) => {
          target.checkStatus = item.checkStatus
          target.lastLatencyMs = item.latencyMs ?? null
          if (item.checkedAt) target.lastCheckedAt = item.checkedAt
        })
        if (item.checkStatus === 1 || item.checkStatus === 2) okCount++
      }
    }
    void notifySuccess(`测速完成：${okCount}/${ids.length} 个监控站点可达`)
  } catch (error: any) {
    void notifyError(error?.response?.data?.message || '站点测速失败，请稍后重试。')
  } finally {
    probingLinks.value = false
  }
}

function clearPrivacyExpiryTimer() {
  if (privacyExpiryTimer) {
    window.clearTimeout(privacyExpiryTimer)
    privacyExpiryTimer = 0
  }
}

/** 同步抹除内存中所有私密分类、链接、弹窗及搜索建议，保证离线与竞态下老板键即时生效。 */
function scrubPrivateDataLocally() {
  closeAllPopovers()
  searchSuggestions.value = []
  searchSuggestionsVisible.value = false
  paletteVisible.value = false
  qrDialogVisible.value = false
  currentQrLink.value = null
  linkDialogVisible.value = false
  categoryDialogVisible.value = false
  editingLink.value = null
  editingCategory.value = null

  const current = portal.value
  if (!current || !current.privacyUnlocked) return
  const privateCatIds = new Set<string>()
  const visibleCats: PortalCategory[] = []
  for (const cat of current.categories) {
    if (cat.isPrivate) {
      privateCatIds.add(cat.id)
      for (const ch of cat.children) privateCatIds.add(ch.id)
      continue
    }
    const visibleChildren = cat.children.filter((ch) => {
      if (ch.isPrivate) {
        privateCatIds.add(ch.id)
        return false
      }
      return true
    })
    visibleCats.push({ ...cat, children: visibleChildren })
  }
  const visibleEditor = current.editor
    ? {
        categoryOptions: current.editor.categoryOptions.filter(
          (opt) => !opt.isPrivate && !privateCatIds.has(opt.id) && (!opt.parentId || !privateCatIds.has(opt.parentId)),
        ),
      }
    : null
  portal.value = {
    ...current,
    privacyUnlocked: false,
    categories: visibleCats,
    featuredLinks: current.featuredLinks.filter((l) => !privateCatIds.has(l.categoryId)),
    editor: visibleEditor,
  }
}

/** 统一重新加载门户：隐私模式解锁期间绕过 localStorage 缓存直接向服务端拉取。 */
async function reloadPortalData(force = true): Promise<boolean> {
  const token = privacyToken.value
  if (!token) {
    return loadPortal(force)
  }
  cancelPending()
  const seq = ++privacyReloadSeq
  const view = isPublicView.value
  const session = authStore.sessionVersion
  try {
    const data = await getPortal(view, token)
    if (
      portalDisposed ||
      seq !== privacyReloadSeq ||
      token !== privacyToken.value ||
      view !== isPublicView.value ||
      session !== authStore.sessionVersion
    ) {
      return false
    }
    if (!data.privacyUnlocked) {
      void lockPrivateCategories(true)
      return false
    }
    portal.value = data
    initSearchEngine(data)
    initExpandedMenu(data)
    if (portalHasConfiguredFaIcons(data)) {
      void ensureFontAwesome().catch(() => {})
    }
    void nextTick(() => {
      if (portalDisposed) return
      setupSectionObserver()
      scheduleSortables()
    })
    return true
  } catch {
    return false
  }
}

async function handlePrivacyUnlocked(payload: { token: string; expiresAtUtc: string }) {
  cancelPending()
  clearPrivacyExpiryTimer()
  const expectedToken = payload.token
  const expectedSession = authStore.sessionVersion
  const expectedView = isPublicView.value
  privacyToken.value = expectedToken
  const expMs = Date.parse(payload.expiresAtUtc)
  const ttlMs = Number.isFinite(expMs) ? Math.max(1000, expMs - Date.now()) : 30 * 60 * 1000
  privacyExpiryTimer = window.setTimeout(() => {
    privacyExpiryTimer = 0
    if (!portalDisposed && privacyToken.value === expectedToken) {
      void lockPrivateCategories(true)
    }
  }, Math.min(ttlMs, 35 * 60 * 1000))

  const ok = await reloadPortalData(true)
  if (
    portalDisposed ||
    privacyToken.value !== expectedToken ||
    authStore.sessionVersion !== expectedSession ||
    isPublicView.value !== expectedView
  ) {
    return
  }
  if (ok && portal.value?.privacyUnlocked) {
    void notifySuccess('私密分类已解锁，按 Ctrl+Shift+P 可随时一键隐藏。')
  } else {
    clearPrivacyExpiryTimer()
    privacyToken.value = ''
    scrubPrivateDataLocally()
    void notifyError('私密分类解锁未能加载，请重新验证。')
  }
}

async function lockPrivateCategories(expired = false) {
  const hadPrivate = Boolean(privacyToken.value || portal.value?.privacyUnlocked)
  ++privacyReloadSeq
  clearPrivacyExpiryTimer()
  privacyToken.value = ''
  cancelPending()
  scrubPrivateDataLocally()
  if (hadPrivate) {
    void notifyInfo(expired ? '私密分类解锁已到期，已自动隐藏' : '私密分类已隐藏')
  }
  await loadPortal(true).catch(() => false)
}

function togglePrivacyLock() {
  if (privacyToken.value || portal.value?.privacyUnlocked) {
    void lockPrivateCategories(false)
  } else {
    privacyDialogVisible.value = true
  }
}

async function openLinkBatch(groupTitle: string, source: PortalLink[]) {
  const links = source.filter((item) => /^https?:\/\//i.test(item.url))
  if (!links.length) return
  if (links.length > 8) {
    const confirmed = await confirmDanger(
      `确认一次在新标签页打开「${groupTitle}」下的 ${links.length} 个链接吗？如浏览器拦截弹窗请允许本站点弹出窗口。`,
      '打开本组链接',
      '全部打开',
    )
    if (!confirmed) return
  }
  for (const link of links) {
    const href = channelOf(link) === 'standby' && link.standbyUrl && /^https?:\/\//i.test(link.standbyUrl)
      ? link.standbyUrl
      : link.url
    window.open(href, '_blank', 'noopener,noreferrer')
  }
}

function openCategoryGroup(category: PortalCategory) {
  return openLinkBatch(category.name, categoryDisplayLinks(category))
}

function openTagGroup() {
  if (!selectedTag.value) return
  return openLinkBatch(`#${selectedTag.value}`, filteredTagEntries.value.map((entry) => entry.link))
}

const categories = computed(() => portal.value?.categories ?? [])

// 置顶区跨一级分类和子分类汇总，保留原链接对象供菜单和访问计数复用。
const pinnedLinks = computed(() => {
  const pinned = new Map<string, PortalLink>()
  for (const category of categories.value) {
    for (const group of [category, ...category.children]) {
      for (const link of group.links) {
        if (link.isPinned) pinned.set(link.id, link)
      }
    }
  }
  return [...pinned.values()].sort(compareLinks).slice(0, 12)
})

const visibleCategories = computed(() => {
  if (navigationLayout.value === 'dock') {
    if (dockCategoryId.value === '__pinned__') return []
    if (dockCategoryId.value) return categories.value.filter(category => category.id === dockCategoryId.value)
    return categories.value
  }
  if (navigationLayout.value === 'topbar' && selectedTopCategoryId.value) {
    return categories.value.filter(category => category.id === selectedTopCategoryId.value)
  }
  return categories.value
})

const showPinnedTiles = computed(() => pinnedLinks.value.length > 0 && (
  (navigationLayout.value === 'topbar' && !selectedTopCategoryId.value) ||
  (navigationLayout.value === 'dock' && (dockCategoryId.value === '__pinned__' || !dockCategoryId.value))
))

// 后台刷新时保留有效选择，分类或最后一个置顶链接被移除时恢复默认入口。
watch([categories, pinnedLinks], ([roots, pins]) => {
  if (!roots.some(category => category.id === selectedTopCategoryId.value)) selectedTopCategoryId.value = ''
  if (!dockCategoryId.value) return
  if (dockCategoryId.value === '__pinned__' && pins.length) return
  if (!roots.some(category => category.id === dockCategoryId.value)) {
    dockCategoryId.value = ''
  }
}, { immediate: true })

watch([navigationLayout, selectedTopCategoryId, dockCategoryId, selectedTag], () => {
  void nextTick(() => {
    if (portalDisposed || !portal.value) return
    if (!sortableFrame) void initializeSortables()
    setupSectionObserver()
  })
})

watch(isPublicView, () => {
  selectedTag.value = ''
})

function compareLinks(left: PortalLink, right: PortalLink) {
  return Number(right.isPinned) - Number(left.isPinned) || right.sortOrder - left.sortOrder
}

/** 按热度排序：置顶优先，其次为时间衰减后的点击热度，最后回落到手动排序。 */
function createHotComparator(now = Date.now()) {
  const heat = new Map<string, number>()
  const heatOf = (link: PortalLink) => {
    let value = heat.get(link.id)
    if (value === undefined) {
      value = heatScore(link.clickCount, link.lastVisitedAt, now)
      heat.set(link.id, value)
    }
    return value
  }
  return (left: PortalLink, right: PortalLink) =>
    Number(right.isPinned) - Number(left.isPinned) || heatOf(right) - heatOf(left) || right.sortOrder - left.sortOrder
}

const sortedLinksMap = computed(() => {
  const map = new Map<string, PortalLink[]>()
  const categories = portal.value?.categories
  if (!categories) return map
  const compare = linkSortMode.value === 'hot' ? createHotComparator() : compareLinks
  for (const category of categories) {
    if (category.links.length) {
      map.set(
        category.id,
        [...category.links].sort(compare),
      )
    }
    for (const child of category.children) {
      if (child.links.length) {
        map.set(
          child.id,
          [...child.links].sort(compare),
        )
      }
    }
  }
  return map
})

// 全部书签按 ID 去重并附带分类路径，供命令面板、主搜索框联想与快捷键共用。
const linkEntries = computed<PaletteLinkEntry[]>(() => {
  const seen = new Set<string>()
  const entries: PaletteLinkEntry[] = []
  for (const category of categories.value) {
    for (const link of category.links) {
      if (seen.has(link.id)) continue
      seen.add(link.id)
      entries.push({ link, categoryId: category.id, categoryPath: category.name })
    }
    for (const child of category.children) {
      for (const link of child.links) {
        if (seen.has(link.id)) continue
        seen.add(link.id)
        entries.push({ link, categoryId: child.id, categoryPath: `${category.name} / ${child.name}` })
      }
    }
  }
  return entries
})

const linkIndex = computed<IndexedLink<PaletteLinkEntry>[]>(() => {
  const mod = pinyinModule.value
  if (!mod) return []
  const now = Date.now()
  return linkEntries.value.map((entry) => mod.indexLink(entry, entry.link, entry.categoryPath, now))
})

const hasStandbyLinks = computed(() => linkEntries.value.some(({ link }) => Boolean(link.standbyUrl)))

// 常用速达：仅在已登录的个人视图展示，按「点击数 × 时间衰减」取前 8 个（直接用轻量 heatScore，无需加载拼音表）。
const frequentLinks = computed(() => {
  if (!authStore.isAuthenticated || isPublicView.value) return []
  const now = Date.now()
  return linkEntries.value
    .map(({ link }) => ({ link, heat: heatScore(link.clickCount, link.lastVisitedAt, now) }))
    .filter((item) => item.heat > 0)
    .sort((left, right) => right.heat - left.heat)
    .slice(0, 8)
    .map((item) => item.link)
})

// Alt+1..9 依次对应置顶书签与常用书签（去重）。
const hotkeyLinks = computed(() => {
  const seen = new Set<string>()
  const result: PortalLink[] = []
  for (const link of [...pinnedLinks.value, ...frequentLinks.value]) {
    if (seen.has(link.id)) continue
    seen.add(link.id)
    result.push(link)
    if (result.length === 9) break
  }
  return result
})
const hotkeyIds = computed(() => hotkeyLinks.value.map((link) => link.id))

function hotkeyHint(link: PortalLink) {
  const position = hotkeyIds.value.indexOf(link.id)
  return position >= 0 ? ` (Alt+${position + 1})` : ''
}

watch(hasStandbyLinks, (has) => {
  if (has) void network.prefetch(linkEntries.value.map(({ link }) => link))
}, { immediate: true })

const domainCache = new Map<string, string>()
function extractDomain(url: string): string {
  const cached = domainCache.get(url)
  if (cached !== undefined) return cached
  let domain = url
  try {
    domain = new URL(url).hostname.replace(/^www\./i, '')
  } catch {
    domain = url
  }
  if (domainCache.size > 4000) domainCache.clear()
  domainCache.set(url, domain)
  return domain
}

function cardSubtitle(link: PortalLink): string {
  const desc = link.description?.trim()
  return desc || extractDomain(link.url)
}

function activeChildTab(category: PortalCategory) {
  const activeId = activeChildTabs.value[category.id]
  if (activeId && category.children.some((child) => child.id === activeId)) {
    return activeId
  }
  return category.links.length ? category.id : category.children[0]?.id || ''
}

function setActiveChildTab(category: PortalCategory, childId: string) {
  activeChildTabs.value[category.id] = childId
  activeSectionId.value = childId
  void nextTick(() => {
    const tabs = childSectionContainerRefs.value[category.id]
    const options = { inline: 'nearest', block: 'nearest', container: 'nearest' } as const
    tabs?.querySelector<HTMLElement>('.portal-child-tab.is-active')?.scrollIntoView(options)
    if (portal.value?.canEdit) void initializeSortables()
  })
}

function parseLinkTags(raw?: string | null): string[] {
  if (!raw) return []
  return raw.split(/[,，;；\s]+/).map(item => item.trim()).filter(Boolean)
}

const hotTags = computed<Array<{ tag: string; count: number }>>(() => {
  const counts = new Map<string, number>()
  for (const { link } of linkEntries.value) {
    const seen = new Set<string>()
    for (const tag of parseLinkTags(link.tags)) {
      const key = tag.toLowerCase()
      if (seen.has(key)) continue
      seen.add(key)
      counts.set(tag, (counts.get(tag) || 0) + 1)
    }
  }
  return [...counts.entries()]
    .map(([tag, count]) => ({ tag, count }))
    .sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag))
    .slice(0, 14)
})

function linkMatchesSelectedTag(link: PortalLink): boolean {
  const active = selectedTag.value
  if (!active) return true
  const needle = active.toLowerCase()
  return parseLinkTags(link.tags).some(tag => tag.toLowerCase() === needle)
}

function toggleTagFilter(tag: string) {
  const next = selectedTag.value === tag ? '' : tag
  selectedTag.value = next
  if (next) {
    scrollToTop()
  }
}

/** 全局标签筛选结果：完全脱离当前选中的侧栏/顶栏/Dock 菜单，跨全站分类聚合去重。 */
const filteredTagEntries = computed<PaletteLinkEntry[]>(() => {
  if (!selectedTag.value) return []
  const compare = linkSortMode.value === 'hot' ? createHotComparator() : compareLinks
  return linkEntries.value
    .filter(({ link }) => linkMatchesSelectedTag(link))
    .sort((left, right) => compare(left.link, right.link))
})

function categoryDisplayLinks(category: PortalCategory): PortalLink[] {
  const containerId = activeLinkContainerId(category)
  return containerId ? sortedLinksMap.value.get(containerId) || [] : []
}

function activeLinkContainerId(category: PortalCategory) {
  if (!category.children.length) {
    return category.id
  }
  return activeChildTab(category)
}

function initSearchEngine(data: PortalResponse) {
  const validValues = [
    ...builtInSearchEngines.map((item) => item.value),
    ...(data.site.customSearchEngines ?? []).map((item) => item.id),
  ]
  const local = localStorage.getItem(SEARCH_ENGINE_KEY)
  const saved = data.site.defaultSearchEngine ?? undefined
  if (data.isAuthenticated && !isPublicView.value && saved && validValues.includes(saved)) {
    searchEngine.value = saved
  } else if (local && validValues.includes(local)) {
    searchEngine.value = local
  } else {
    searchEngine.value = saved && validValues.includes(saved) ? saved : 'google'
    localStorage.removeItem(SEARCH_ENGINE_KEY)
  }
}

function initExpandedMenu(data: PortalResponse) {
  for (const category of data.categories) {
    if (!(category.id in expandedMenu.value)) {
      expandedMenu.value[category.id] = false
    }
  }
}

function openLoginDialog() {
  loginDialogVisible.value = true
}

function openAdmin() {
  router.push('/admin')
}

async function logout() {
  const confirmed = await confirmDanger('确认退出登录吗？', '退出确认', '退出')
  if (!confirmed) return
  ++privacyReloadSeq
  clearPrivacyExpiryTimer()
  privacyToken.value = ''
  scrubPrivateDataLocally()
  authStore.clear()
  isPublicView.value = false
  await loadPortal(true)
}

function getTargetTenantId(): string | undefined {
  return isPublicView.value ? PUBLIC_TENANT_ID : undefined
}

async function setPublicView(publicView: boolean) {
  if (isPublicView.value === publicView) {
    return
  }
  isPublicView.value = publicView
  await loadPortal(true)
}

function openSearchEngine(keyword: string) {
  const q = encodeURIComponent(keyword)
  const matched = searchEngines.value.find((item) => item.value === searchEngine.value) ?? builtInSearchEngines[0]!
  const targetUrl = matched.urlTemplate.replace(/\{q\}/g, q)
  if (!/^https?:\/\//i.test(targetUrl)) return
  window.open(targetUrl, '_blank', 'noopener,noreferrer')
}

let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null
let searchRequestId = 0

async function onSearchInput(event?: Event) {
  const requestId = ++searchRequestId
  const keyword = searchKeyword.value.trim()
  const publicView = isPublicView.value
  if (searchDebounceTimer) clearTimeout(searchDebounceTimer)
  searchDebounceTimer = null
  searchSuggestionIndex.value = -1
  searchSuggestions.value = []
  searchSuggestionsVisible.value = false
  if (!keyword || (event instanceof InputEvent && event.isComposing)) return

  // 本地零延迟模糊 + 拼音匹配优先（首次输入时按需加载拼音模块）；加载失败或本地无结果时回落到服务端检索。
  try {
    const mod = pinyinModule.value ?? await ensurePinyinModule()
    if (portalDisposed || requestId !== searchRequestId) return
    const local = mod.rankIndexedLinks(keyword, linkIndex.value, 8)
    if (local.length) {
      searchSuggestions.value = local.map(({ value }) => ({
        id: value.link.id,
        title: value.link.title,
        url: value.link.url,
        standbyUrl: value.link.standbyUrl,
        description: value.link.description,
        iconUrl: value.link.iconUrl,
        categoryName: value.categoryPath,
      }))
      searchSuggestionsVisible.value = true
      return
    }
  } catch {
    if (portalDisposed || requestId !== searchRequestId) return
  }

  searchDebounceTimer = setTimeout(async () => {
    searchDebounceTimer = null
    try {
      const results = await searchPortal(keyword, publicView, privacyToken.value || undefined)
      if (portalDisposed || requestId !== searchRequestId) return
      searchSuggestions.value = results.slice(0, 8)
      searchSuggestionsVisible.value = searchSuggestions.value.length > 0
    } catch {
      if (portalDisposed || requestId !== searchRequestId) return
      searchSuggestions.value = []
      searchSuggestionsVisible.value = false
    }
  }, 250)
}

function handleSearchKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if (!searchSuggestionsVisible.value || searchSuggestions.value.length === 0) {
    if (e.key === 'Enter') void runSearch()
    return
  }

  if (e.key === 'ArrowDown') {
    e.preventDefault()
    searchSuggestionIndex.value = (searchSuggestionIndex.value + 1) % searchSuggestions.value.length
    scrollActiveSuggestionIntoView()
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    searchSuggestionIndex.value =
      searchSuggestionIndex.value <= 0
        ? searchSuggestions.value.length - 1
        : searchSuggestionIndex.value - 1
    scrollActiveSuggestionIntoView()
  } else if (e.key === 'Enter') {
    e.preventDefault()
    if (searchSuggestionIndex.value >= 0 && searchSuggestionIndex.value < searchSuggestions.value.length) {
      selectSuggestion(searchSuggestions.value[searchSuggestionIndex.value])
    } else {
      void runSearch()
    }
  } else if (e.key === 'Escape') {
    closeSearchSuggestions()
  }
}

function handleSearchFocusOut(event: FocusEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) closeSearchSuggestions()
}

function selectSuggestion(item: PortalSearchResult) {
  const link = linkEntries.value.find((entry) => entry.link.id === item.id)?.link
  if (link) void openLink(link)
  else window.open(item.url, '_blank', 'noopener,noreferrer')
  closeSearchSuggestions()
}

function scrollActiveSuggestionIntoView() {
  void nextTick(() => {
    const active = searchSuggestRef.value?.querySelector<HTMLElement>('.portal-suggest__item.is-active')
    active?.scrollIntoView({ block: 'nearest' })
  })
}

function closeAllPopovers(except?: 'create' | 'engine' | 'suggest' | 'linkMenu' | 'categoryMenu') {
  if (except !== 'create') createMenuVisible.value = false
  if (except !== 'engine') searchEngineMenuVisible.value = false
  if (except !== 'suggest') closeSearchSuggestions()
  if (except !== 'linkMenu') closeContextMenu()
  if (except !== 'categoryMenu') closeCategoryContextMenu()
}

function closeSearchSuggestions() {
  ++searchRequestId
  if (searchDebounceTimer) clearTimeout(searchDebounceTimer)
  searchDebounceTimer = null
  searchSuggestionsVisible.value = false
  searchSuggestionIndex.value = -1
}

async function runSearch() {
  const keyword = searchKeyword.value.trim()
  closeSearchSuggestions()
  if (!keyword) {
    void notifyWarning('请输入关键词。')
    return
  }
  openSearchEngine(keyword)
}

/**
 * 打开链接并记录访问。auto 模式下主链需探测时先同步打开空白页保留用户激活，
 * 探测完成后再跳转，避免被浏览器弹窗拦截。
 * @param useStandby 强制使用备用地址（若存在）
 */
async function openLink(link: PortalLink, useStandby = false) {
  const tenantId = portal.value?.tenant.id
  let pending: Window | null = null
  if (!useStandby && network.needsProbe(link, tenantId)) {
    pending = window.open('', '_blank')
    if (pending) {
      try {
        pending.opener = null
        pending.document.title = link.title
        const meta = pending.document.createElement('meta')
        meta.name = 'referrer'
        meta.content = 'no-referrer'
        pending.document.head?.appendChild(meta)
      } catch {
        // 空白页不可访问时直接跳转即可。
      }
    }
  }
  const resolved = await network.resolve(link, useStandby, tenantId)
  if (pending && !pending.closed) pending.location.replace(resolved.url)
  else if (!pending) window.open(resolved.url, '_blank', 'noopener,noreferrer')
  if (resolved.switched) void notifyInfo('已自动切换至备用地址')

  try {
    await clickPortalLink(link.id)
    updateLocalLink(link.id, (item) => {
      item.clickCount += 1
      item.lastVisitedAt = new Date().toISOString()
    })
  } catch {
    // ignore click tracking
  }
}

function updateLocalLink(id: string, patch: (link: PortalLink) => void) {
  if (!portal.value) return
  for (const category of portal.value.categories) {
    for (const link of category.links) {
      if (link.id === id) patch(link)
    }
    for (const child of category.children) {
      for (const link of child.links) {
        if (link.id === id) patch(link)
      }
    }
  }
}

function setNetworkMode(mode: typeof network.mode.value) {
  network.setMode(mode)
  void notifySuccess(`双链模式：${network.modeMeta.value.label}`)
  if (mode === 'auto') void network.prefetch(linkEntries.value.map(({ link }) => link))
}

function cycleNetworkMode() {
  const index = networkModes.findIndex((item) => item.mode === network.mode.value)
  setNetworkMode(networkModes[(index + 1) % networkModes.length].mode)
}

function channelOf(link: PortalLink) {
  return network.channelOf(link, portal.value?.tenant.id)
}

function toggleLinkSortMode() {
  linkSortMode.value = linkSortMode.value === 'hot' ? 'default' : 'hot'
}

function openPalette(initialQuery = '') {
  closeAllPopovers()
  paletteLoaded.value = true
  void ensurePinyinModule().catch(() => {})
  paletteVisible.value = true
  if (initialQuery) {
    if (paletteRef.value) {
      void nextTick(() => paletteRef.value?.setQuery(initialQuery))
    } else {
      pendingPaletteQuery.value = initialQuery
    }
  }
}

/** 临时预览主题：写入 ?preview 查询参数，不修改站点配置。 */
function previewTheme(name: string | null) {
  const query = { ...router.currentRoute.value.query }
  if (name) query.preview = name
  else delete query.preview
  void router.replace({ query })
}

const paletteCommands = computed<PaletteCommand[]>(() => {
  const commands: PaletteCommand[] = []
  if (!isDarkLocked.value) {
    commands.push({
      id: 'dark',
      label: isDark.value ? '切换亮色模式' : '切换暗色模式',
      icon: isDark.value ? 'sun' : 'moon',
      keywords: 'theme dark light 明暗 夜间 深色 浅色',
      quick: true,
      run: toggleDarkMode,
    })
  }
  commands.push({ id: 'refresh', label: '强制刷新数据', icon: 'refresh', keywords: 'reload refresh 刷新', quick: true, run: () => void refreshPortal() })
  if (portal.value?.hasPrivateCategories || privacyToken.value) {
    commands.push({
      id: 'privacy-lock',
      label: privacyToken.value ? '隐藏私密分类（老板键）' : '解锁私密分类',
      hint: 'Ctrl+Shift+P',
      icon: privacyToken.value ? 'unlock' : 'lock',
      keywords: 'privacy secret lock unlock boss 私密 隐私 解锁 隐藏 老板键',
      run: togglePrivacyLock,
    })
  }
  if (portal.value?.canEdit && monitoredLinkIds.value.length > 0) {
    commands.push({
      id: 'probe-links',
      label: '测速监控站点',
      icon: 'activity',
      keywords: 'probe ping latency status 测速 延迟 状态 监控',
      run: () => void probeMonitoredLinks(),
    })
  }
  if (portal.value?.site.allowSubmissions) {
    commands.push({
      id: 'submit-link',
      label: '推荐好站（访客投稿）',
      icon: 'plus',
      keywords: 'submit recommend 推荐 投稿 好站',
      run: () => { submitDialogVisible.value = true },
    })
  }
  if (portal.value?.canEdit) {
    commands.push(
      { id: 'new-link', label: '新建链接', icon: 'plus', keywords: 'add link 添加 书签', quick: true, run: () => openCreateLink() },
      { id: 'new-category', label: '新建分类', icon: 'folder-add', keywords: 'add category 添加 目录', run: () => openCreateCategory() },
    )
  }
  if (authStore.isAuthenticated) {
    commands.push({
      id: 'view',
      label: isPublicView.value ? '切换到我的视图' : '切换到公共视图',
      icon: isPublicView.value ? 'user' : 'globe',
      keywords: 'view public mine 我的 公共',
      run: () => void setPublicView(!isPublicView.value),
    })
  }
  if (hasStandbyLinks.value) {
    for (const item of networkModes) {
      commands.push({
        id: 'network-' + item.mode,
        label: `双链模式：${item.label}`,
        hint: network.mode.value === item.mode ? '当前' : undefined,
        icon: 'link',
        keywords: 'network standby 内网 外网 备用 主链 备链',
        run: () => setNetworkMode(item.mode),
      })
    }
  }
  commands.push({
    id: 'sort',
    label: linkSortMode.value === 'hot' ? '链接按默认顺序排列' : '链接按热度排序',
    icon: 'collection',
    keywords: 'sort hot 排序 热度 常用',
    run: toggleLinkSortMode,
  })
  if (portal.value?.canEdit) {
    commands.push({ id: 'admin', label: '进入后台管理', icon: 'setting', keywords: 'admin settings 设置 管理', run: openAdmin })
  }
  for (const theme of themeOptions) {
    commands.push({
      id: 'theme-' + theme.name,
      label: `预览主题：${theme.title}`,
      hint: activeTheme.value === theme.name ? '当前' : undefined,
      icon: 'collection',
      keywords: `theme skin 主题 皮肤 ${theme.name}`,
      run: () => previewTheme(theme.name),
    })
  }
  if (typeof router.currentRoute.value.query.preview === 'string') {
    commands.push({ id: 'theme-reset', label: '退出主题预览', icon: 'times', keywords: 'theme reset 恢复 主题', run: () => previewTheme(null) })
  }
  commands.push({ id: 'top', label: '返回顶部', icon: 'top', keywords: 'top 顶部', run: scrollToTop })
  if (authStore.isAuthenticated) {
    commands.push({ id: 'logout', label: '退出登录', icon: 'logout', keywords: 'logout 注销', run: () => void logout() })
  } else {
    commands.push({ id: 'login', label: '登录管理', icon: 'login', keywords: 'login 登录', quick: true, run: openLoginDialog })
  }
  return commands
})

function searchFromPalette(keyword: string) {
  openSearchEngine(keyword)
}

async function copyLinkUrl(link: PortalLink) {
  try {
    await navigator.clipboard.writeText(link.url)
    void notifySuccess('链接已复制。')
  } catch {
    void notifyError('无法访问剪贴板，请手动复制。')
  }
}

function openCreateCategory(parentId?: string) {
  editingCategory.value = null
  defaultParentId.value = parentId || null
  categoryDialogVisible.value = true
}

function openEditCategory(category: PortalCategory) {
  editingCategory.value = category
  defaultParentId.value = null
  categoryDialogVisible.value = true
}

async function submitCategory(payload: SavePortalCategoryRequest) {
  saving.value = true
  try {
    if (editingCategory.value) {
      await updateCategory(editingCategory.value.id, payload, getTargetTenantId())
      void notifySuccess('分类已更新。')
    } else {
      await createCategory(payload, getTargetTenantId())
      void notifySuccess('分类已创建。')
    }
    categoryDialogVisible.value = false
    notifyPortalDataChanged()
    await reloadPortalData(true)
  } catch (error: any) {
    void notifyError(error?.response?.data?.message || '分类保存失败。')
  } finally {
    saving.value = false
  }
}

async function removeCategory(category: PortalCategory) {
  const confirmed = await confirmDanger(`确认将分类「${category.name}」移入回收站吗？30 天内可在后台回收站恢复。`, '移入回收站', '移入回收站')
  if (!confirmed) return
  try {
    await deleteCategory(category.id, getTargetTenantId())
    void notifySuccess('分类已移入回收站。')
    notifyPortalDataChanged()
    await reloadPortalData(true)
  } catch (error: any) {
    void notifyError(error?.response?.data?.message || '分类删除失败。')
  }
}

function openCreateLink(categoryId?: string, prefill: LaunchLinkPrefill | null = null) {
  editingLink.value = null
  defaultCategoryId.value = categoryId || null
  linkPrefill.value = prefill
  linkDialogVisible.value = true
}

function openEditLink(link: PortalLink) {
  editingLink.value = link
  defaultCategoryId.value = null
  linkPrefill.value = null
  linkDialogVisible.value = true
}

async function submitLink(payload: SavePortalLinkRequest) {
  saving.value = true
  try {
    if (editingLink.value) {
      await updateLink(editingLink.value.id, payload, getTargetTenantId())
      void notifySuccess('链接已更新。')
    } else {
      await createLink(payload, getTargetTenantId())
      void notifySuccess('链接已创建。')
    }
    linkDialogVisible.value = false
    notifyPortalDataChanged()
    await reloadPortalData(true)
  } catch (error: any) {
    void notifyError(error?.response?.data?.message || '链接保存失败。')
  } finally {
    saving.value = false
  }
}

async function removeLink(link: PortalLink) {
  const confirmed = await confirmDanger(`确认将链接「${link.title}」移入回收站吗？30 天内可在后台回收站恢复。`, '移入回收站', '移入回收站')
  if (!confirmed) return
  try {
    await deleteLink(link.id, getTargetTenantId())
    void notifySuccess('链接已移入回收站。')
    notifyPortalDataChanged()
    await reloadPortalData(true)
  } catch (error: any) {
    void notifyError(error?.response?.data?.message || '链接删除失败。')
  }
}

function openMobileSidebar() {
  mobileSidebarOpen.value = true
}

function selectTopCategory(id: string) {
  selectedTag.value = ''
  selectedTopCategoryId.value = id
  scrollToTop()
}

function selectDockCategory(id: string) {
  selectedTag.value = ''
  dockCategoryId.value = id
  scrollToTop()
}

function isSidebarCategoryActive(category: PortalCategory) {
  if (selectedTag.value) return false
  return activeSectionId.value === category.id || category.children.some(child => child.id === activeSectionId.value)
}

// 顶栏和桌面点击分类后会关闭抽屉，再次打开时直接列出当前分类的子项。
function isSidebarCategoryExpanded(category: PortalCategory) {
  return category.children.length > 0 && (hasDesktopSidebar.value
    ? Boolean(expandedMenu.value[category.id])
    : isSidebarCategoryActive(category))
}

// 抽屉中的目标分类可能尚未渲染，先解除筛选或切换桌面，再定位分区。
function revealSidebarCategory(category: PortalCategory) {
  if (navigationLayout.value === 'topbar') selectedTopCategoryId.value = ''
  if (navigationLayout.value === 'dock') dockCategoryId.value = category.id
  mobileSidebarOpen.value = false
}

function navigateCategory(category: PortalCategory) {
  const exitingTag = Boolean(selectedTag.value)
  if (exitingTag) {
    selectedTag.value = ''
  }
  if (!hasDesktopSidebar.value) {
    revealSidebarCategory(category)
    void nextTick(() => scrollToSection(category.id))
    return
  }
  if (exitingTag) {
    void nextTick(() => scrollToSection(category.id))
  } else {
    scrollToSection(category.id)
  }
  if (category.children.length) {
    const expanded = !expandedMenu.value[category.id]
    expandedMenu.value[category.id] = expanded
    if (portal.value?.canEdit && expanded) {
      void nextTick(() => {
        initializeSortables()
      })
    }
    return
  }
  mobileSidebarOpen.value = false
}

function anchorId(categoryId: string) {
  return `section-${categoryId}`
}

// 键盘激活的点击事件没有指针坐标，菜单靠近触发按钮显示。
function menuAnchor(event: MouseEvent) {
  if (event.type === 'click' && !event.detail && event.currentTarget instanceof HTMLElement) {
    const rect = event.currentTarget.getBoundingClientRect()
    return { x: rect.left, y: rect.bottom }
  }
  return { x: event.clientX, y: event.clientY }
}

function openContextMenu(link: PortalLink, event: MouseEvent) {
  closeAllPopovers('linkMenu')
  contextMenu.value = {
    visible: true,
    ...menuAnchor(event),
    link,
  }
  void nextTick(() => {
    if (linkMenuRef.value) {
      linkMenuRef.value.querySelector('button')?.focus({ preventScroll: true })
      linkMenuSize.value = {
        width: linkMenuRef.value.offsetWidth,
        height: linkMenuRef.value.offsetHeight,
      }
    }
  })
}

function closeContextMenu() {
  contextMenu.value.visible = false
  contextMenu.value.link = null
}

function openCategoryContextMenu(category: PortalCategory, event: MouseEvent) {
  if (!portal.value?.canEdit) return
  event.preventDefault()
  event.stopPropagation()
  closeAllPopovers('categoryMenu')
  categoryContextMenu.value = {
    visible: true,
    ...menuAnchor(event),
    category,
  }
  void nextTick(() => {
    if (categoryMenuRef.value) {
      categoryMenuRef.value.querySelector('button')?.focus({ preventScroll: true })
      categoryMenuSize.value = {
        width: categoryMenuRef.value.offsetWidth,
        height: categoryMenuRef.value.offsetHeight,
      }
    }
  })
}

function closeCategoryContextMenu() {
  categoryContextMenu.value.visible = false
  categoryContextMenu.value.category = null
}

async function copyLink(link: PortalLink) {
  closeContextMenu()
  await copyLinkUrl(link)
}

function showQrCode(link: PortalLink) {
  currentQrLink.value = link
  qrDialogVisible.value = true
  closeContextMenu()
}

function getAnchorOffset() {
  const topbar = mainScrollRef.value?.querySelector<HTMLElement>('.portal-topbar')
  if (topbar) {
    const pos = window.getComputedStyle(topbar).position
    if (pos === 'sticky' || pos === 'fixed') {
      return topbar.offsetHeight + 14
    }
  }
  return 20
}

function focusHeroSearch() {
  scrollToTop()
  window.setTimeout(() => {
    searchInputRef.value?.focus()
    searchInputRef.value?.select()
  }, 120)
}

let scrollTarget: number | null = null
let scrollIdleTimer = 0

function scrollBehavior(): ScrollBehavior {
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth'
}

function scrollToTop() {
  scrollTarget = null
  const container = mainScrollRef.value || window
  container.scrollTo({ top: 0, behavior: scrollBehavior() })
}

// 平滑滚动经过其他分区时保留点击的高亮，目标坐标限制在实际可滚动范围内。
function scrollToSection(categoryId: string, selectedId = categoryId) {
  const el = document.getElementById(anchorId(categoryId))
  if (!el) return
  activeSectionId.value = selectedId
  const container = mainScrollRef.value
  const top = el.getBoundingClientRect().top - getAnchorOffset()
  const behavior = scrollBehavior()
  if (!container) {
    window.scrollTo({ top: top + window.scrollY, behavior })
    return
  }
  const y = top - container.getBoundingClientRect().top + container.scrollTop
  const target = Math.max(0, Math.min(y, container.scrollHeight - container.clientHeight))
  scrollTarget = Math.abs(target - container.scrollTop) > 1 ? target : null
  window.clearTimeout(scrollIdleTimer)
  container.scrollTo({ top: target, behavior })
}

async function refreshPortal() {
  if (refreshing.value) return
  refreshing.value = true
  try {
    const refreshed = await reloadPortalData(true)
    if (refreshed) {
      void notifySuccess('已强制刷新最新数据')
    } else if (portal.value) {
      void notifyError('刷新失败，请稍后重试')
    }
  } finally {
    refreshing.value = false
  }
}

function selectChildCategory(category: PortalCategory, childId: string) {
  selectedTag.value = ''
  revealSidebarCategory(category)
  setActiveChildTab(category, childId)
  void nextTick(() => scrollToSection(category.id, childId))
}

function toggleCreateMenu() {
  const next = !createMenuVisible.value
  closeAllPopovers(next ? 'create' : undefined)
  createMenuVisible.value = next
}

function closeCreateMenu() {
  createMenuVisible.value = false
}

function toggleSearchEngineMenu() {
  const next = !searchEngineMenuVisible.value
  closeAllPopovers(next ? 'engine' : undefined)
  searchEngineMenuVisible.value = next
}

function selectSearchEngine(value: string) {
  searchEngine.value = value
  searchEngineMenuVisible.value = false
  localStorage.setItem(SEARCH_ENGINE_KEY, value)
  if (authStore.isAuthenticated && !isPublicView.value && value.length <= 20) {
    updateSearchEngine(value).catch(() => {})
  }
}

async function handleLoginSuccess() {
  if (authStore.token && !authStore.user) {
    void authStore.loadProfile().catch(() => {})
  }
  await loadPortal(true)
  const pending = pendingLaunchAdd
  pendingLaunchAdd = undefined
  if (pending !== undefined && !portalDisposed) openLaunchAdd(pending)
}

/** PWA 快捷方式与系统分享（share_target）使用的 query 参数。 */
const LAUNCH_QUERY_KEYS = ['action', 'share_title', 'share_text', 'share_url'] as const
/** 未登录时暂存的分享收藏，登录成功后继续打开新建链接弹窗；undefined 表示没有待处理项。 */
let pendingLaunchAdd: LaunchLinkPrefill | null | undefined

/** 返回文本中第一个有效的 http(s) 链接；分享来源常把链接夹在正文里。 */
function extractHttpUrl(...values: string[]): string {
  for (const value of values) {
    for (const candidate of value.match(/https?:\/\/[^\s<>"'，。；、（）【】]+/gi) || []) {
      try {
        const url = new URL(candidate.replace(/[),.;!?]+$/, ''))
        if (url.protocol === 'http:' || url.protocol === 'https:') return url.href
      } catch {
        // 继续尝试下一个候选链接。
      }
    }
  }
  return ''
}

/**
 * 解析启动 query：action=search 打开命令面板；action=add 或分享参数里含 http(s) 链接时打开新建链接弹窗。
 * 处理完立即用 history.replaceState 清理这些参数（保留 preview 等其它参数），刷新页面不会重复弹出。
 */
function consumeLaunchQuery(): { kind: 'search' } | { kind: 'add'; prefill: LaunchLinkPrefill | null } | null {
  const url = new URL(window.location.href)
  const params = url.searchParams
  if (!LAUNCH_QUERY_KEYS.some((key) => params.has(key))) return null
  const action = params.get('action')
  const shareTitle = (params.get('share_title') || '').trim()
  const shareText = (params.get('share_text') || '').trim()
  const sharedUrl = extractHttpUrl(params.get('share_url') || '', shareText, shareTitle)
  for (const key of LAUNCH_QUERY_KEYS) params.delete(key)
  window.history.replaceState(window.history.state, '', `${url.pathname}${url.search}${url.hash}`)
  if (action === 'search') return { kind: 'search' }
  if (sharedUrl) {
    const textTitle = shareText.replace(/https?:\/\/\S+/gi, '').trim()
    const title = (shareTitle && !/^https?:\/\//i.test(shareTitle) ? shareTitle : textTitle).slice(0, 120)
    return { kind: 'add', prefill: { url: sharedUrl, title } }
  }
  if (action === 'add') return { kind: 'add', prefill: null }
  if (shareTitle || shareText) void notifyWarning('分享内容中没有可收藏的 http/https 链接。')
  return null
}

function openLaunchAdd(prefill: LaunchLinkPrefill | null) {
  if (portal.value?.canEdit) {
    openCreateLink(undefined, prefill)
    return
  }
  if (!authStore.isAuthenticated) {
    pendingLaunchAdd = prefill
    void notifyInfo('登录后即可新建链接。')
    openLoginDialog()
    return
  }
  void notifyWarning('当前视图无法新建链接，请切换到我的视图后重试。')
}

function handleLaunchQuery() {
  const launch = consumeLaunchQuery()
  if (!launch) return
  if (launch.kind === 'search') openPalette()
  else openLaunchAdd(launch.prefill)
}

function setChildContainerRef(categoryId: string, element: unknown) {
  childSectionContainerRefs.value[categoryId] = element instanceof HTMLElement ? element : null
}

function setLinkContainerRef(categoryId: string | null, element: unknown) {
  if (!categoryId) return
  linkContainerRefs.value[categoryId] = element instanceof HTMLElement ? element : null
}

function destroySortables() {
  for (const sortable of sortables) {
    sortable.destroy()
  }
  sortables.length = 0
}

type SortEndEvent = {
  item: HTMLElement
  from: HTMLElement
  oldIndex: number
  newIndex: number
  oldDraggableIndex: number
  newDraggableIndex: number
}

// 读取拖拽结果后立即还原 Vue 管理的 DOM，成功时由服务端数据重排，断网时也能保留原顺序。
function sortHandler(message: string, kind: 'category' | 'link' = 'category') {
  return async (evt: SortEndEvent) => {
    if (evt.oldIndex === evt.newIndex) return
    const { from, item, oldIndex, newIndex } = evt
    const ids = Array.from(from.children, (element) => (element as HTMLElement).dataset[`${kind}Id`])
      .filter((id): id is string => Boolean(id))
    from.insertBefore(item, from.children[oldIndex + Number(newIndex < oldIndex)] ?? null)
    if (evt.oldDraggableIndex === evt.newDraggableIndex || saving.value || loading.value || !portal.value?.canEdit) return

    const session = authStore.sessionVersion
    const view = isPublicView.value
    const current = () => !portalDisposed && session === authStore.sessionVersion && view === isPublicView.value
    saving.value = true
    try {
      const submit = kind === 'link' ? sortLinks : sortCategories
      await submit(ids, getTargetTenantId())
      if (!current()) return
      const refreshed = await reloadPortalData(true)
      if (!refreshed && current()) void notifyError('排序已保存，刷新失败，请稍后重试')
    } catch (error: any) {
      if (!current()) return
      void notifyError(error?.response?.data?.message || message)
      await reloadPortalData(true)
    } finally {
      saving.value = false
    }
  }
}

async function initializeSortables() {
  const generation = ++sortableGeneration
  destroySortables()

  if (portalDisposed || !portal.value?.canEdit) {
    return
  }

  const Sortable = (await import('sortablejs')).default
  if (portalDisposed || generation !== sortableGeneration || !portal.value?.canEdit) return

  const sortableOpts = {
    animation: 160,
    delay: 250,
    delayOnTouchOnly: true,
    touchStartThreshold: 5,
    ghostClass: 'portal-card--ghost',
    chosenClass: 'portal-card--chosen',
  }

  if (sidebarNavRef.value) {
    sortables.push(
      Sortable.create(sidebarNavRef.value, {
        animation: 160,
        delay: 250,
        delayOnTouchOnly: true,
        touchStartThreshold: 5,
        draggable: '.portal-sidebar__group',
        handle: '.portal-sidebar__drag',
        ghostClass: 'portal-sidebar__group--ghost',
        onEnd: sortHandler('分类排序失败。'),
      }),
    )
  }

  for (const root of portal.value.categories) {
    const childContainer = sidebarChildrenRefs.value[root.id]
    if (childContainer && root.children.length > 1) {
      sortables.push(
        Sortable.create(childContainer, {
          animation: 160,
          delay: 250,
          delayOnTouchOnly: true,
          touchStartThreshold: 5,
          draggable: '.portal-sidebar__child-item',
          handle: '.portal-sidebar__child-drag',
          ghostClass: 'portal-sidebar__child-item--ghost',
          onEnd: sortHandler('子分类排序失败。'),
        }),
      )
    }
  }

  if (rootSectionContainerRef.value && visibleCategories.value.length > 1) {
    sortables.push(
      Sortable.create(rootSectionContainerRef.value, {
        ...sortableOpts,
        draggable: '.portal-section',
        handle: '.portal-section__drag',
        onEnd: sortHandler('一级分类排序失败。'),
      }),
    )
  }

  for (const root of visibleCategories.value) {
    const childContainer = childSectionContainerRefs.value[root.id]
    if (childContainer && root.children.length > 1) {
      sortables.push(
        Sortable.create(childContainer, {
          ...sortableOpts,
          draggable: '.portal-child-tab[data-category-id]',
          onEnd: sortHandler('二级分类排序失败。'),
        }),
      )
    }

    const activeContainerId = activeLinkContainerId(root)
    const activeLinksContainer = activeContainerId ? linkContainerRefs.value[activeContainerId] : null
    const activeLinksCount = activeContainerId ? (sortedLinksMap.value.get(activeContainerId)?.length ?? 0) : 0
    if (activeLinksContainer && activeLinksCount > 1 && linkSortMode.value !== 'hot' && !selectedTag.value) {
      const isChildContainer = activeContainerId !== root.id
      sortables.push(
        Sortable.create(activeLinksContainer, {
          ...sortableOpts,
          draggable: '.portal-card',
          handle: '.portal-card__icon',
          onEnd: sortHandler(isChildContainer ? '子分类链接排序失败。' : '链接排序失败。', 'link'),
        }),
      )
    }
  }
}

function normalizeSectionId(sectionId: string) {
  return sectionId.replace('section-', '')
}

function setActiveSectionIfNotChild(sectionId: string) {
  const parent = portal.value?.categories.find((item) => item.id === sectionId)
  if (parent && parent.children.some((child) => child.id === activeSectionId.value)) {
    return
  }
  activeSectionId.value = sectionId
}

function updateActiveSection() {
  const container = mainScrollRef.value
  scrolledDown.value = (container?.scrollTop || 0) > 260

  if (scrollTarget !== null && container) {
    window.clearTimeout(scrollIdleTimer)
    if (Math.abs(container.scrollTop - scrollTarget) <= 1) {
      scrollTarget = null
    } else {
      // 手势打断平滑滚动后，根据最终停留位置恢复高亮。
      scrollIdleTimer = window.setTimeout(() => {
        scrollTarget = null
        scheduleActiveSectionUpdate()
      }, 160)
    }
    return
  }

  if (!cachedSections.length) {
    activeSectionId.value = ''
    return
  }

  if (!container) {
    setActiveSectionIfNotChild(normalizeSectionId(cachedSections[0].id))
    return
  }

  const activationOffset = getAnchorOffset() + 8
  const { scrollTop, clientHeight, scrollHeight } = container

  if (scrollTop <= 4) {
    setActiveSectionIfNotChild(normalizeSectionId(cachedSections[0].id))
    return
  }

  if (scrollTop + clientHeight >= scrollHeight - 4) {
    setActiveSectionIfNotChild(normalizeSectionId(cachedSections[cachedSections.length - 1].id))
    return
  }

  const containerTop = container.getBoundingClientRect().top
  const activationLine = scrollTop + activationOffset
  let currentSection = cachedSections[0]

  for (const section of cachedSections) {
    const sectionTop = section.getBoundingClientRect().top - containerTop + scrollTop
    if (sectionTop <= activationLine) {
      currentSection = section
    } else {
      break
    }
  }

  setActiveSectionIfNotChild(normalizeSectionId(currentSection.id))
}

function scheduleActiveSectionUpdate() {
  if (activeSectionFrame) return
  activeSectionFrame = window.requestAnimationFrame(() => {
    activeSectionFrame = 0
    updateActiveSection()
  })
}

function handleMainScroll() {
  closeContextMenu()
  closeCategoryContextMenu()
  scheduleActiveSectionUpdate()
}

function setupSectionObserver() {
  cachedSections = rootSectionContainerRef.value
    ? Array.from(rootSectionContainerRef.value.querySelectorAll<HTMLElement>('.portal-section[id]'))
    : []
  updateActiveSection()
}

function handlePortalKeydown(event: KeyboardEvent) {
  const hasDialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"], dialog[open]')).some(
    (element) => element.getClientRects().length > 0,
  )
  if (hasDialog) return

  // Ctrl/Cmd + Shift + P 隐私分类老板键：已解锁时秒锁隐藏，未解锁时弹出解锁框。
  if ((event.ctrlKey || event.metaKey) && event.shiftKey && !event.altKey && event.key.toLowerCase() === 'p') {
    if (privacyToken.value || portal.value?.hasPrivateCategories) {
      event.preventDefault()
      togglePrivacyLock()
    }
    return
  }

  // Ctrl/Cmd + K 唤起命令面板；`/` 仍聚焦主搜索框。
  if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    mobileSidebarOpen.value = false
    openPalette()
    return
  }
  const tag = (event.target as HTMLElement | null)?.tagName
  const isTyping = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (event.target as HTMLElement | null)?.isContentEditable
  // Alt+1..9 直接打开前 9 个置顶/常用书签，输入时不触发。
  if (event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey && !isTyping && /^Digit[1-9]$/.test(event.code)) {
    const link = hotkeyLinks.value[Number(event.code.slice(5)) - 1]
    if (link) {
      event.preventDefault()
      void openLink(link)
    }
    return
  }
  if (!mobileSidebarOpen.value && event.key === '/' && !isTyping && !event.ctrlKey && !event.metaKey && !event.altKey) {
    event.preventDefault()
    searchInputRef.value?.focus()
    return
  }

  if (event.key !== 'Escape') return
  if (mobileSidebarOpen.value) mobileSidebarOpen.value = false
  mainScrollRef.value?.querySelector<HTMLButtonElement>(
    '.portal-card__more[aria-expanded="true"], .portal-section__more[aria-expanded="true"]',
  )?.focus({ preventScroll: true })
  closeSearchSuggestions()
  searchEngineMenuVisible.value = false
  closeCreateMenu()
  closeContextMenu()
  closeCategoryContextMenu()
}

function handleGlobalClick(e: MouseEvent) {
  const target = e.target as HTMLElement
  if (!target.closest('.portal-hero')) {
    closeSearchSuggestions()
    searchEngineMenuVisible.value = false
  }
  if (!target.closest('.portal-create-wrap')) {
    closeCreateMenu()
  }
}

onMounted(async () => {
  document.addEventListener('visibilitychange', handleMotionVisibility)
  handleMotionVisibility()
  window.addEventListener('resize', handleViewportResize)
  window.addEventListener('keydown', handlePortalKeydown)
  window.addEventListener('click', closeContextMenu)
  window.addEventListener('click', closeCategoryContextMenu)
  window.addEventListener('click', handleGlobalClick)
  window.addEventListener('scroll', closeContextMenu)
  window.addEventListener('scroll', closeCategoryContextMenu)
  mainScrollRef.value?.addEventListener('scroll', handleMainScroll, { passive: true })

  decorFrame = window.requestAnimationFrame(() => {
    decorReady.value = true
  })

  // 分区观察器由 onApplied 在数据渲染后建立，这里不再重复执行。
  await loadPortal()
  if (portalDisposed) return
  if (authStore.token && !authStore.user) {
    void authStore.loadProfile().catch(() => {})
  }
  handleLaunchQuery()
})

onBeforeUnmount(() => {
  portalDisposed = true
  ++privacyReloadSeq
  clearPrivacyExpiryTimer()
  ++sortableGeneration
  closeSearchSuggestions()
  document.removeEventListener('visibilitychange', handleMotionVisibility)
  window.removeEventListener('resize', handleViewportResize)
  window.removeEventListener('keydown', handlePortalKeydown)
  window.removeEventListener('click', closeContextMenu)
  window.removeEventListener('click', closeCategoryContextMenu)
  window.removeEventListener('click', handleGlobalClick)
  window.removeEventListener('scroll', closeContextMenu)
  window.removeEventListener('scroll', closeCategoryContextMenu)
  mainScrollRef.value?.removeEventListener('scroll', handleMainScroll)
  destroySortables()
  if (activeSectionFrame) window.cancelAnimationFrame(activeSectionFrame)
  if (decorFrame) window.cancelAnimationFrame(decorFrame)
  if (sortableFrame) window.cancelAnimationFrame(sortableFrame)
  window.clearTimeout(skeletonTimer)
  window.clearTimeout(scrollIdleTimer)
})
</script>

<template>
  <div
    class="portal-page"
    :class="[
      'theme-' + activeTheme,
      'navigation-' + navigationLayout,
      navigationLayout === 'workspace' ? 'view-' + workspaceViewMode : '',
      { 'motion-paused': motionPaused, 'is-editable': Boolean(portal?.canEdit), 'has-wallpaper': Boolean(wallpaperSrc) },
    ]"
  >
    <div v-if="wallpaperSrc" class="portal-wallpaper" :style="wallpaperStyle" aria-hidden="true">
      <div class="portal-wallpaper__img" :style="{ backgroundImage: `url(${JSON.stringify(wallpaperSrc)})` }"></div>
      <div class="portal-wallpaper__scrim"></div>
    </div>
    <div v-if="decorReady && themeDef.decor === 'particles'" class="theme-particles" aria-hidden="true">
      <span
        v-for="particle in 12"
        :key="particle"
        class="theme-particles__trail"
        :style="{
          left: `${(particle * 37) % 100}%`,
          '--particle-time': `${12 + (particle % 5) * 2}s`,
          '--particle-delay': `${-particle * 2.3}s`,
          '--particle-size': `${9 + (particle % 4) * 3}px`,
          '--particle-drift': `${(particle % 2 ? 1 : -1) * (30 + particle * 4)}px`,
        }"
      >
        <span class="theme-particles__glyph"></span>
      </span>
    </div>

    <div v-else-if="decorReady && themeDef.decor === 'starfall'" class="sakura-starfall" aria-hidden="true">
      <span
        v-for="star in 18"
        :key="star"
        class="sakura-starfall__trail"
        :style="{
          left: `${(star * 37) % 100}%`,
          '--fall-time': `${13 + (star % 6) * 2}s`,
          '--fall-delay': `${-star * 2.7}s`,
          '--star-size': `${10 + (star % 4) * 4}px`,
          '--star-drift': `${(star % 2 ? 1 : -1) * (25 + star * 3)}px`,
          '--twinkle-time': `${3.2 + (star % 5) * 0.7}s`,
        }"
      >
        <span class="sakura-starfall__star">{{ star % 3 === 0 ? '✧' : '✦' }}</span>
      </span>
    </div>

    <div v-if="mobileSidebarOpen" class="portal-sidebar-overlay" @click="mobileSidebarOpen = false"></div>

    <aside ref="sidebarRef" :inert="!mobileSidebarOpen && viewportWidth <= 1160" class="portal-sidebar" :class="{ 'is-mobile-open': mobileSidebarOpen }">
      <div class="portal-sidebar__logo" :class="{ 'is-full': portal?.site.logoMode === 'full' }">
        <template v-if="portal">
          <template v-if="portal.site.logoMode === 'full'">
            <img
              v-if="portal.site.logoUrl && !logoFailed"
              :src="portal.site.logoUrl"
              :alt="portal.site.title"
              class="portal-sidebar__logo-img-full"
              @error="logoFailed = true"
            />
            <div v-else class="portal-sidebar__logo-full-fallback">
              <span class="portal-sidebar__logo-letter-full">{{ portal.site.logoText || 'N' }}</span>
              <span class="portal-sidebar__logo-title-full">{{ portal.site.title || 'NestHub' }}</span>
            </div>
          </template>
          <template v-else>
            <img
              v-if="portal.site.logoUrl && !logoFailed"
              :src="portal.site.logoUrl"
              :alt="portal.site.title"
              class="portal-sidebar__logo-img"
              @error="logoFailed = true"
            />
            <span v-else class="portal-sidebar__logo-letter">{{ portal.site.logoText || 'N' }}</span>
            <span class="portal-sidebar__logo-title">{{ portal.site.title || 'NestHub' }}</span>
          </template>
        </template>
        <button
          class="portal-sidebar__close"
          type="button"
          title="关闭导航"
          aria-label="关闭导航"
          @click="mobileSidebarOpen = false"
        >
          <UiIcon name="times" :size="16" />
        </button>
      </div>

      <nav ref="sidebarNavRef" class="portal-sidebar__nav">
        <div
          v-for="category in categories"
          :key="category.id"
          class="portal-sidebar__group"
          :class="{ 'is-expanded': isSidebarCategoryExpanded(category) }"
          :data-category-id="category.id"
        >
          <a
            class="portal-sidebar__link"
            :href="'#' + anchorId(category.id)"
            :title="category.name"
            :aria-expanded="hasDesktopSidebar && category.children.length ? Boolean(expandedMenu[category.id]) : undefined"
            :aria-current="!selectedTag && activeSectionId === category.id ? 'location' : undefined"
            :class="{ 'is-active': isSidebarCategoryActive(category) }"
            @click.prevent="navigateCategory(category)"
          >
            <span v-if="portal?.canEdit" class="portal-sidebar__drag">
              <ConfiguredIcon
                :icon="category.icon"
                fallback="bars"
                :icon-class="category.icon ? 'portal-sidebar__link-icon' : 'portal-sidebar__grip'"
              />
            </span>
            <ConfiguredIcon
              v-else
              :icon="category.icon"
              fallback="folder"
              icon-class="portal-sidebar__link-icon"
            />
            <span class="portal-sidebar__link-text">{{ category.name }}</span>
            <span
              v-if="category.children.length && !hasDesktopSidebar"
              class="portal-sidebar__child-count"
            >
              {{ category.children.length }}
            </span>
            <UiIcon
              v-if="category.children.length && hasDesktopSidebar"
              :name="expandedMenu[category.id] ? 'angle-down' : 'angle-right'"
              class="portal-sidebar__link-arrow"
              :size="13"
            />
          </a>

          <transition name="sidebar-slide">
            <div
              v-if="isSidebarCategoryExpanded(category)"
              class="portal-sidebar__children"
              :ref="(el: any) => { sidebarChildrenRefs[category.id] = el as HTMLElement | null }"
            >
              <div
                v-for="child in category.children"
                :key="child.id"
                class="portal-sidebar__child-item"
                :data-category-id="child.id"
              >
                <a
                  class="portal-sidebar__child-link"
                  :href="'#' + anchorId(category.id)"
                  :title="child.name"
                  :aria-current="!selectedTag && activeSectionId === child.id ? 'location' : undefined"
                  :class="{ 'is-active': !selectedTag && activeSectionId === child.id }"
                  @click.prevent="selectChildCategory(category, child.id)"
                >
                  <span v-if="portal?.canEdit" class="portal-sidebar__child-drag">
                    <ConfiguredIcon
                      :icon="child.icon"
                      fallback="bars"
                      :icon-class="child.icon ? 'portal-sidebar__child-icon' : 'portal-sidebar__grip'"
                    />
                  </span>
                  <ConfiguredIcon
                    v-else
                    :icon="child.icon"
                    fallback="folder-open"
                    icon-class="portal-sidebar__child-icon"
                  />
                  <span>{{ child.name }}</span>
                </a>
              </div>
            </div>
          </transition>
        </div>
      </nav>

      <div class="portal-sidebar__footer">
        <div class="portal-sidebar__footer-grid">
          <button
            type="button"
            class="portal-sidebar__footer-btn portal-sidebar__footer-btn--full"
            @click="mobileSidebarOpen = false; openPalette()"
          >
            <UiIcon name="search" :size="14" />
            <span>快速搜索 / 命令</span>
          </button>
          <button
            v-if="authStore.isAuthenticated"
            type="button"
            class="portal-sidebar__footer-btn portal-sidebar__footer-btn--full"
            @click="setPublicView(!isPublicView); mobileSidebarOpen = false"
          >
            <UiIcon :name="isPublicView ? 'user' : 'globe'" :size="14" />
            <span>{{ isPublicView ? '切回我的视图' : '切换公共视图' }}</span>
          </button>

          <template v-if="portal?.canEdit">
            <button
              type="button"
              class="portal-sidebar__footer-btn portal-sidebar__footer-btn--primary"
              @click="mobileSidebarOpen = false; openCreateLink()"
            >
              <UiIcon name="plus" :size="14" />
              <span>加链接</span>
            </button>
            <button
              type="button"
              class="portal-sidebar__footer-btn"
              @click="mobileSidebarOpen = false; openCreateCategory()"
            >
              <UiIcon name="folder-add" :size="14" />
              <span>加分类</span>
            </button>
            <button
              type="button"
              class="portal-sidebar__footer-btn"
              @click="mobileSidebarOpen = false; openAdmin()"
            >
              <UiIcon name="setting" :size="14" />
              <span>后台管理</span>
            </button>
            <button
              type="button"
              class="portal-sidebar__footer-btn portal-sidebar__footer-btn--danger"
              @click="mobileSidebarOpen = false; logout()"
            >
              <UiIcon name="logout" :size="14" />
              <span>退出登录</span>
            </button>
            <button
              type="button"
              class="portal-sidebar__footer-btn portal-sidebar__footer-btn--full"
              :disabled="refreshing"
              @click="mobileSidebarOpen = false; refreshPortal()"
            >
              <UiIcon name="refresh" :size="14" />
              <span>强制刷新</span>
            </button>
          </template>

          <template v-else>
            <button
              type="button"
              class="portal-sidebar__footer-btn"
              :class="{ 'portal-sidebar__footer-btn--full': authStore.isAuthenticated }"
              :disabled="refreshing"
              @click="mobileSidebarOpen = false; refreshPortal()"
            >
              <UiIcon name="refresh" :size="14" />
              <span>强制刷新</span>
            </button>
            <button
              v-if="!authStore.isAuthenticated"
              type="button"
              class="portal-sidebar__footer-btn portal-sidebar__footer-btn--primary"
              @click="mobileSidebarOpen = false; openLoginDialog()"
            >
              <UiIcon name="login" :size="14" />
              <span>登录管理</span>
            </button>
          </template>
        </div>
      </div>
    </aside>

    <main ref="mainScrollRef" class="portal-main" :inert="mobileSidebarOpen && viewportWidth <= 1160">
      <div v-if="decorReady && themeDef.decor === 'particles'" class="theme-ambient" aria-hidden="true">
        <span></span><span></span>
      </div>

      <header class="portal-topbar">
        <div class="portal-topbar__left">
          <button
            class="portal-hamburger"
            type="button"
            title="打开导航"
            aria-label="打开导航"
            :aria-expanded="mobileSidebarOpen"
            @click="openMobileSidebar"
          >
            <UiIcon name="bars" :size="18" />
          </button>
          <button type="button" class="portal-topbar__brand" title="返回顶部" @click="scrollToTop">
            <img
              v-if="portal?.site.logoUrl && !logoFailed"
              class="portal-topbar__brand-img"
              :class="{ 'portal-topbar__brand-img--full': portal.site.logoMode === 'full' }"
              :src="portal.site.logoUrl"
              :alt="portal.site.logoMode === 'full' ? portal.site.title || 'NestHub' : ''"
              @error="logoFailed = true"
            />
            <span v-else class="portal-topbar__brand-letter">{{ portal?.site.logoText || 'N' }}</span>
            <span
              v-if="!(portal?.site.logoMode === 'full' && portal.site.logoUrl && !logoFailed)"
              class="portal-topbar__brand-title"
            >{{ portal?.site.title || 'NestHub' }}</span>
          </button>
          <div v-if="navigationLayout === 'workspace'" class="portal-view-switch" role="group" aria-label="显示方式">
            <button
              v-for="{ mode, label } in workspaceViews"
              :key="mode"
              type="button"
              class="portal-view-switch__btn"
              :class="{ 'is-active': workspaceViewMode === mode }"
              :aria-pressed="workspaceViewMode === mode"
              @click="workspaceViewMode = mode"
            >{{ label }}</button>
          </div>
        </div>

        <nav v-if="navigationLayout === 'topbar' && portal?.categories?.length" class="portal-topbar__center" aria-label="分类筛选">
          <div class="portal-top-pills">
            <button
              type="button"
              class="portal-top-pill"
              :class="{ 'is-active': !selectedTag && selectedTopCategoryId === '' }"
              :aria-pressed="!selectedTag && selectedTopCategoryId === ''"
              @click="selectTopCategory('')"
            >全部</button>
            <button
              v-for="category in portal.categories"
              :key="category.id"
              type="button"
              class="portal-top-pill"
              :class="{ 'is-active': !selectedTag && selectedTopCategoryId === category.id }"
              :aria-pressed="!selectedTag && selectedTopCategoryId === category.id"
              @click="selectTopCategory(category.id)"
            >{{ category.name }}</button>
          </div>
        </nav>

        <div v-else-if="navigationLayout === 'classic' || navigationLayout === 'workspace'" class="portal-topbar__center portal-topbar__search">
          <div class="portal-search-shell" @focusout="handleSearchFocusOut">
            <button
              class="portal-search-engine-btn"
              type="button"
              :aria-expanded="searchEngineMenuVisible"
              aria-label="选择搜索引擎"
              @click.stop="toggleSearchEngineMenu"
            >
              <span>{{ currentSearchEngineLabel }}</span>
              <UiIcon :name="searchEngineMenuVisible ? 'caret-up' : 'caret-down'" :size="12" />
            </button>
            <input
              ref="searchInputRef"
              v-model="searchKeyword"
              class="portal-search-field"
              role="combobox"
              aria-autocomplete="list"
              aria-controls="portal-search-listbox"
              :aria-expanded="searchSuggestionsVisible && searchSuggestions.length > 0"
              :aria-activedescendant="searchSuggestionIndex >= 0 ? `portal-suggest-opt-${searchSuggestionIndex}` : undefined"
              aria-label="搜索收藏或搜索引擎"
              autocomplete="off"
              :placeholder="portal?.site.searchPlaceholder || '搜索书签或全网关键词…'"
              @input="onSearchInput"
              @compositionstart="closeSearchSuggestions()"
              @compositionend="onSearchInput"
              @keydown="handleSearchKeydown"
              @focus="closeAllPopovers('suggest'); searchSuggestionsVisible = searchSuggestions.length > 0"
            />
            <kbd v-if="!searchKeyword" class="portal-search-kbd" aria-hidden="true">/</kbd>
            <button
              class="portal-search-submit"
              type="button"
              title="搜索"
              aria-label="搜索"
              @click="runSearch"
            >
              <UiIcon name="search" :size="16" />
            </button>

            <transition name="portal-engine-pop">
              <div v-if="searchEngineMenuVisible" class="portal-engine-menu" @click.stop>
                <button
                  v-for="option in searchEngines"
                  :key="option.value"
                  type="button"
                  class="portal-engine-menu__item"
                  :class="{ 'is-active': option.value === searchEngine }"
                  @click="selectSearchEngine(option.value)"
                >
                  {{ option.label }}
                </button>
              </div>
            </transition>

            <transition name="portal-suggest">
              <div
                v-if="searchSuggestionsVisible && searchSuggestions.length"
                id="portal-search-listbox"
                ref="searchSuggestRef"
                class="portal-suggest"
                role="listbox"
              >
                <button
                  v-for="(item, idx) in searchSuggestions"
                  :id="`portal-suggest-opt-${idx}`"
                  :key="item.id"
                  type="button"
                  role="option"
                  tabindex="-1"
                  @mousedown.prevent
                  :aria-selected="idx === searchSuggestionIndex"
                  class="portal-suggest__item"
                  :class="{ 'is-active': idx === searchSuggestionIndex }"
                  @click="selectSuggestion(item)"
                >
                  <img
                    v-if="item.iconUrl && safeIconSource(item.iconUrl)"
                    :src="safeIconSource(item.iconUrl)"
                    class="portal-suggest__icon"
                    width="18"
                    height="18"
                    loading="lazy"
                    decoding="async"
                    referrerpolicy="no-referrer"
                    alt=""
                    @error="item.iconUrl = null"
                  />
                  <UiIcon v-else name="link" class="portal-suggest__icon-fallback" :size="14" />
                  <span class="portal-suggest__title">{{ item.title }}</span>
                  <span class="portal-suggest__category">{{ item.categoryName }}</span>
                </button>
                <div class="portal-suggest__footer">按回车搜索更多，↑↓ 选择，Enter 打开</div>
              </div>
            </transition>
          </div>
        </div>

        <div class="portal-topbar__actions">
          <button
            v-if="scrolledDown && viewportWidth <= 1160"
            type="button"
            class="portal-tool-btn"
            title="快速搜索"
            aria-label="快速搜索"
            @click="focusHeroSearch"
          >
            <UiIcon name="search" :size="15" />
          </button>

          <div v-if="authStore.isAuthenticated" class="portal-viewbar">
            <button
              class="portal-view-toggle"
              type="button"
              :title="isPublicView ? '切换到我的视图' : '切换到公共视图'"
              @click="setPublicView(!isPublicView)"
            >
              <span :class="{ 'is-active': !isPublicView }">我的</span>
              <span :class="{ 'is-active': isPublicView }">公共</span>
            </button>
          </div>

          <button
            v-if="hasStandbyLinks"
            type="button"
            class="portal-tool-btn portal-zone-btn"
            :data-mode="network.mode.value"
            :title="`双链模式：${network.modeMeta.value.label}（点击切换）`"
            :aria-label="`双链模式：${network.modeMeta.value.label}，点击切换`"
            @click="cycleNetworkMode"
          >
            <UiIcon name="link" :size="15" />
            <span class="portal-zone-btn__text">{{ network.modeMeta.value.short }}</span>
          </button>

          <button
            type="button"
            class="portal-tool-btn"
            :disabled="isDarkLocked"
            :title="isDarkLocked ? '当前主题固定为深色模式' : isDark ? '切换亮色模式' : '切换暗色模式'"
            :aria-label="isDarkLocked ? '当前主题固定为深色模式' : isDark ? '切换亮色模式' : '切换暗色模式'"
            @click="toggleDarkMode"
          >
            <UiIcon :name="isDark ? 'sun' : 'moon'" :size="16" />
          </button>

          <button
            v-if="portal?.hasPrivateCategories || privacyToken"
            type="button"
            class="portal-tool-btn"
            :class="{ 'is-active-lock': Boolean(privacyToken) }"
            :title="privacyToken ? '隐藏私密分类（老板键 Ctrl+Shift+P）' : '解锁私密分类（Ctrl+Shift+P）'"
            :aria-label="privacyToken ? '隐藏私密分类' : '解锁私密分类'"
            @click="togglePrivacyLock"
          >
            <UiIcon :name="privacyToken ? 'unlock' : 'lock'" :size="15" />
          </button>

          <button
            v-if="portal?.canEdit && monitoredLinkIds.length > 0"
            type="button"
            class="portal-tool-btn"
            :class="{ 'is-refreshing': probingLinks }"
            :disabled="probingLinks"
            :title="`测速 ${monitoredLinkIds.length} 个监控站点`"
            aria-label="测速监控站点"
            @click="probeMonitoredLinks"
          >
            <UiIcon name="activity" :size="15" />
          </button>

          <button
            type="button"
            class="portal-tool-btn portal-tool-btn--refresh"
            :class="{ 'is-refreshing': refreshing }"
            :disabled="refreshing"
            title="强制刷新数据"
            aria-label="强制刷新数据"
            @click="refreshPortal"
          >
            <UiIcon name="refresh" :size="15" />
          </button>

          <template v-if="portal?.canEdit">
            <div class="portal-create-wrap">
              <button
                type="button"
                class="portal-create-btn"
                :aria-expanded="createMenuVisible"
                aria-label="新建链接或分类"
                @click.stop="toggleCreateMenu"
              >
                <UiIcon name="plus" :size="15" />
                <span>新建</span>
                <UiIcon :name="createMenuVisible ? 'caret-up' : 'caret-down'" :size="11" />
              </button>

              <transition name="portal-engine-pop">
                <div v-if="createMenuVisible" class="portal-create-menu" @click.stop>
                  <button
                    type="button"
                    class="portal-create-menu__item"
                    @click="closeCreateMenu(); openCreateLink()"
                  >
                    <UiIcon name="link" :size="14" />
                    <span>添加链接</span>
                  </button>
                  <button
                    type="button"
                    class="portal-create-menu__item"
                    @click="closeCreateMenu(); openCreateCategory()"
                  >
                    <UiIcon name="folder-add" :size="14" />
                    <span>添加分类</span>
                  </button>
                </div>
              </transition>
            </div>

            <button
              type="button"
              class="portal-tool-btn portal-tool-btn--label"
              title="后台管理"
              aria-label="后台管理"
              @click="openAdmin"
            >
              <UiIcon name="setting" :size="15" />
              <span>后台管理</span>
            </button>

            <button
              type="button"
              class="portal-tool-btn portal-tool-btn--danger"
              title="退出登录"
              aria-label="退出登录"
              @click="logout"
            >
              <UiIcon name="logout" :size="15" />
            </button>
          </template>

          <template v-else>
            <button
              v-if="!authStore.isAuthenticated"
              type="button"
              class="portal-login-btn"
              title="登录管理导航"
              aria-label="登录"
              @click="openLoginDialog"
            >
              <UiIcon name="login" :size="15" />
              <span>登录</span>
            </button>
          </template>
        </div>
      </header>

      <div class="portal-content">
        <section v-if="navigationLayout === 'topbar' || navigationLayout === 'dock'" class="portal-hero" aria-label="搜索引擎与站内检索">
          <div v-if="navigationLayout === 'dock'" class="portal-hero__clock">
            <div class="portal-clock-time">{{ timeText }}</div>
            <div class="portal-clock-date">{{ dateText }} · {{ greeting }}</div>
          </div>
          <div v-else-if="navigationLayout === 'topbar'" class="portal-hero__eyebrow">
            {{ dateText }} · {{ greeting }} · 按 <kbd>/</kbd> 或 <kbd>⌘K</kbd> 随时检索
          </div>
          <div class="portal-search-shell" @focusout="handleSearchFocusOut">
            <button
              class="portal-search-engine-btn"
              type="button"
              :aria-expanded="searchEngineMenuVisible"
              aria-label="选择搜索引擎"
              @click.stop="toggleSearchEngineMenu"
            >
              <span>{{ currentSearchEngineLabel }}</span>
              <UiIcon :name="searchEngineMenuVisible ? 'caret-up' : 'caret-down'" :size="12" />
            </button>
            <input
              ref="searchInputRef"
              v-model="searchKeyword"
              class="portal-search-field"
              role="combobox"
              aria-autocomplete="list"
              aria-controls="portal-search-listbox"
              :aria-expanded="searchSuggestionsVisible && searchSuggestions.length > 0"
              :aria-activedescendant="searchSuggestionIndex >= 0 ? `portal-suggest-opt-${searchSuggestionIndex}` : undefined"
              aria-label="搜索收藏或搜索引擎"
              autocomplete="off"
              :placeholder="portal?.site.searchPlaceholder || '搜索书签或全网关键词…'"
              @input="onSearchInput"
              @compositionstart="closeSearchSuggestions()"
              @compositionend="onSearchInput"
              @keydown="handleSearchKeydown"
              @focus="closeAllPopovers('suggest'); searchSuggestionsVisible = searchSuggestions.length > 0"
            />
            <kbd v-if="!searchKeyword" class="portal-search-kbd" aria-hidden="true">/</kbd>
            <button
              class="portal-search-submit"
              type="button"
              title="搜索"
              aria-label="搜索"
              @click="runSearch"
            >
              <UiIcon name="search" :size="16" />
            </button>

            <transition name="portal-engine-pop">
              <div v-if="searchEngineMenuVisible" class="portal-engine-menu" @click.stop>
                <button
                  v-for="option in searchEngines"
                  :key="option.value"
                  type="button"
                  class="portal-engine-menu__item"
                  :class="{ 'is-active': option.value === searchEngine }"
                  @click="selectSearchEngine(option.value)"
                >
                  {{ option.label }}
                </button>
              </div>
            </transition>

            <transition name="portal-suggest">
              <div
                v-if="searchSuggestionsVisible && searchSuggestions.length"
                id="portal-search-listbox"
                ref="searchSuggestRef"
                class="portal-suggest"
                role="listbox"
              >
                <button
                  v-for="(item, idx) in searchSuggestions"
                  :id="`portal-suggest-opt-${idx}`"
                  :key="item.id"
                  type="button"
                  role="option"
                  tabindex="-1"
                  @mousedown.prevent
                  :aria-selected="idx === searchSuggestionIndex"
                  class="portal-suggest__item"
                  :class="{ 'is-active': idx === searchSuggestionIndex }"
                  @click="selectSuggestion(item)"
                >
                  <img
                    v-if="item.iconUrl && safeIconSource(item.iconUrl)"
                    :src="safeIconSource(item.iconUrl)"
                    class="portal-suggest__icon"
                    width="18"
                    height="18"
                    loading="lazy"
                    decoding="async"
                    referrerpolicy="no-referrer"
                    alt=""
                    @error="item.iconUrl = null"
                  />
                  <UiIcon v-else name="link" class="portal-suggest__icon-fallback" :size="14" />
                  <span class="portal-suggest__title">{{ item.title }}</span>
                  <span class="portal-suggest__category">{{ item.categoryName }}</span>
                </button>
                <div class="portal-suggest__footer">按回车搜索更多，↑↓ 选择，Enter 打开</div>
              </div>
            </transition>
          </div>
          <DesktopWidgets
            v-if="navigationLayout === 'dock' && portal"
            :synced="Boolean(authStore.isAuthenticated && !isPublicView)"
            :tenant-id="portal.tenant.id"
          />
        </section>
        <PortalSkeleton v-if="skeletonVisible && loading && !portal" />

        <section v-else-if="portalError && !portal" class="portal-feedback" role="alert">
          <strong>加载未完成</strong>
          <p>{{ portalError }}</p>
          <button
            type="button"
            class="portal-btn portal-btn--primary"
            :disabled="loading"
            :aria-busy="loading"
            @click="loadPortal(true)"
          >
            重新加载
          </button>
        </section>

        <section v-else-if="!loading && portal && !portal.categories.length" class="portal-feedback">
          <UiIcon name="collection" :size="32" />
          <h2>{{ portal.canEdit ? '从第一个分类开始' : '这里还没有收藏' }}</h2>
          <p>
            {{
              portal.canEdit
                ? '先创建分类，再添加常用网址，整理你的导航空间。'
                : '当前空间暂未展示链接，稍后再来看看。'
            }}
          </p>
          <button
            v-if="portal.canEdit"
            type="button"
            class="portal-btn portal-btn--primary"
            @click="openCreateCategory()"
          >
            创建分类
          </button>
        </section>

        <section v-if="!selectedTag && pinnedLinks.length && navigationLayout === 'workspace'" class="portal-pinned portal-pinned--chips" aria-label="置顶快捷">
          <div class="portal-pinned__chips">
            <button
              v-for="link in pinnedLinks"
              :key="'chip-' + link.id"
              type="button"
              class="portal-pin-chip"
              :title="link.title"
              @click="openLink(link)"
              @contextmenu.prevent="openContextMenu(link, $event)"
            >
              <span class="portal-pin-chip__icon">
                <ConfiguredIcon v-if="link.fontIcon" :icon="link.fontIcon" fallback="link" />
                <PortalSiteIcon v-else :url="link.url" :icon-url="link.iconUrl" :title="link.title" />
              </span>
              <span class="portal-pin-chip__label">{{ link.title }}</span>
            </button>
          </div>
        </section>

        <div v-if="isOffline || updateReady" class="portal-pwa-bar" role="status" aria-live="polite">
          <span v-if="isOffline" class="portal-pwa-pill portal-pwa-pill--offline">
            <span class="portal-pwa-dot" aria-hidden="true"></span>
            当前处于离线状态 · 正在浏览本地缓存
          </span>
          <button
            v-if="updateReady"
            type="button"
            class="portal-pwa-pill portal-pwa-pill--update"
            @click="reloadForUpdate"
          >
            发现新版本 · 点击刷新生效
          </button>
        </div>

        <section
          v-if="hotTags.length && categories.length"
          class="portal-tag-section"
          :class="{ 'is-collapsed': tagsCollapsed }"
          aria-label="按标签筛选书签"
        >
          <div class="portal-tag-section__head-row">
            <button
              type="button"
              class="portal-frequent__head"
              :aria-expanded="!tagsCollapsed"
              aria-controls="portal-tag-list"
              @click="tagsCollapsed = !tagsCollapsed"
            >
              <span class="portal-frequent__title">热门标签</span>
              <span class="portal-frequent__meta">跨分类筛选 · {{ hotTags.length }}</span>
              <UiIcon :name="tagsCollapsed ? 'angle-right' : 'angle-down'" :size="13" class="portal-frequent__arrow" />
            </button>
            <button
              v-if="tagsCollapsed && selectedTag"
              type="button"
              class="portal-tag-chip is-active"
              title="点击清除当前标签筛选"
              @click="selectedTag = ''"
            >
              <span>#{{ selectedTag }}</span>
              <UiIcon name="times" :size="11" />
            </button>
          </div>
          <div v-show="!tagsCollapsed" id="portal-tag-list" class="portal-tag-bar">
            <button
              type="button"
              class="portal-tag-chip"
              :class="{ 'is-active': !selectedTag }"
              :aria-pressed="!selectedTag"
              @click="selectedTag = ''"
            >
              全部
            </button>
            <button
              v-for="item in hotTags"
              :key="item.tag"
              type="button"
              class="portal-tag-chip"
              :class="{ 'is-active': selectedTag === item.tag }"
              :aria-pressed="selectedTag === item.tag"
              @click="toggleTagFilter(item.tag)"
            >
              <span>#{{ item.tag }}</span>
              <span class="portal-tag-chip__count">{{ item.count }}</span>
            </button>
          </div>
        </section>

        <section
          v-if="!selectedTag && frequentLinks.length && categories.length"
          class="portal-frequent"
          :class="{ 'is-collapsed': frequentCollapsed }"
          aria-label="常用速达"
        >
          <button
            type="button"
            class="portal-frequent__head"
            :aria-expanded="!frequentCollapsed"
            aria-controls="portal-frequent-list"
            @click="frequentCollapsed = !frequentCollapsed"
          >
            <span class="portal-frequent__title">常用速达</span>
            <span class="portal-frequent__meta">按访问热度 · {{ frequentLinks.length }}</span>
            <UiIcon :name="frequentCollapsed ? 'angle-right' : 'angle-down'" :size="13" class="portal-frequent__arrow" />
          </button>
          <div v-show="!frequentCollapsed" id="portal-frequent-list" class="portal-frequent__list">
            <button
              v-for="link in frequentLinks"
              :key="'freq-' + link.id"
              type="button"
              class="portal-frequent__chip"
              :title="link.title + hotkeyHint(link)"
              @click="openLink(link)"
              @contextmenu.prevent="openContextMenu(link, $event)"
            >
              <span class="portal-frequent__icon">
                <ConfiguredIcon v-if="link.fontIcon" :icon="link.fontIcon" fallback="link" />
                <PortalSiteIcon v-else :url="link.url" :icon-url="link.iconUrl" :title="link.title" />
              </span>
              <span class="portal-frequent__label">{{ link.title }}</span>
            </button>
          </div>
        </section>

        <!-- 独立标签筛选视图：完全脱离左侧/顶栏/Dock 分类菜单，全站跨分类聚合展示 -->
        <section
          v-if="selectedTag && categories.length"
          class="portal-section portal-section--tag-view"
          aria-label="标签筛选结果"
        >
          <div class="portal-section__head">
            <div class="portal-section__title">
              <span class="portal-section__tag-hash" aria-hidden="true">#</span>
              <h2>{{ selectedTag }}</h2>
              <span class="portal-section__count">{{ filteredTagEntries.length }}</span>
            </div>
            <div class="portal-section__tools">
              <button
                v-if="filteredTagEntries.length > 1"
                type="button"
                class="portal-section__open-all"
                :title="`在新标签页打开标签 #${selectedTag} 下的全部 ${filteredTagEntries.length} 个链接`"
                @click.stop="openTagGroup"
              >
                <UiIcon name="external" :size="12" />
                <span>打开本组</span>
              </button>
              <button
                type="button"
                class="portal-section__sort"
                :class="{ 'is-active': linkSortMode === 'hot' }"
                :aria-pressed="linkSortMode === 'hot'"
                :title="linkSortMode === 'hot' ? '当前按热度排序，点击恢复默认排序' : '当前为默认排序，点击按热度排序'"
                @click.stop="toggleLinkSortMode"
              >
                <span class="portal-section__sort-dot" aria-hidden="true"></span>
                <span>{{ linkSortMode === 'hot' ? '按热度' : '默认排序' }}</span>
              </button>
              <button
                type="button"
                class="portal-section__clear-tag"
                title="退出标签筛选，返回全部分类"
                @click="selectedTag = ''"
              >
                <UiIcon name="times" :size="12" />
                <span>清除筛选</span>
              </button>
            </div>
          </div>

          <div v-if="filteredTagEntries.length" class="portal-grid">
            <article
              v-for="entry in filteredTagEntries"
              :key="entry.link.id"
              class="portal-card"
              :class="{ 'is-pinned': entry.link.isPinned }"
              :data-link-id="entry.link.id"
              @click="openLink(entry.link)"
              @contextmenu.prevent="openContextMenu(entry.link, $event)"
            >
              <button class="portal-card__main" type="button">
                <span class="portal-card__icon">
                  <ConfiguredIcon v-if="entry.link.fontIcon" :icon="entry.link.fontIcon" fallback="link" />
                  <PortalSiteIcon v-else :url="entry.link.url" :icon-url="entry.link.iconUrl" :title="entry.link.title" />
                  <span
                    v-if="entry.link.standbyUrl"
                    class="portal-card__channel"
                    :class="{ 'is-standby': channelOf(entry.link) === 'standby' }"
                    :title="channelOf(entry.link) === 'standby' ? '当前通道：备用地址' : '当前通道：主地址'"
                  >{{ channelOf(entry.link) === 'standby' ? '备' : '主' }}</span>
                  <span
                    v-if="portal?.canEdit && entry.link.checkStatus === 3"
                    class="portal-card__dead"
                    title="上次巡检不可达 · 建议检查或右键切换备用链"
                    aria-label="链接上次巡检不可达"
                  ></span>
                </span>

                <div class="portal-card__copy">
                  <strong :title="`${entry.link.title}（${entry.categoryPath}）`">{{ entry.link.title }}</strong>
                  <p :title="`${entry.categoryPath} · ${cardSubtitle(entry.link)}`">{{ cardSubtitle(entry.link) }}</p>
                </div>

                <span
                  v-if="latencyBadgeMeta(entry.link)"
                  class="portal-card__latency"
                  :data-status="latencyBadgeMeta(entry.link)!.status"
                  :title="latencyBadgeMeta(entry.link)!.title"
                >{{ latencyBadgeMeta(entry.link)!.text }}</span>

                <span v-if="entry.link.isPinned" class="portal-card__pin" title="置顶" aria-hidden="true"></span>
                <span
                  v-if="entry.link.checkStatus === 3"
                  class="portal-card__dead"
                  title="链接可能已失效"
                  role="img"
                  aria-label="链接可能已失效"
                ></span>
                <span class="portal-card__arrow" aria-hidden="true">
                  <UiIcon name="external" :size="13" />
                </span>
              </button>
              <button
                type="button"
                class="portal-card__more"
                :aria-expanded="contextMenu.link?.id === entry.link.id"
                :aria-label="entry.link.title + '的更多操作'"
                @click.stop="openContextMenu(entry.link, $event)"
              >
                <UiIcon name="ellipsis-h" :size="16" />
              </button>
            </article>
          </div>
          <div v-else class="portal-tag-empty">
            <p>标签 <strong>#{{ selectedTag }}</strong> 下暂无书签。</p>
            <button type="button" class="portal-btn portal-btn--primary" @click="selectedTag = ''">
              返回全部书签
            </button>
          </div>
        </section>

        <div
          v-else-if="categories.length"
          ref="rootSectionContainerRef"
          :class="{ 'portal-dock-stage': navigationLayout === 'dock' }"
          :style="navigationLayout === 'dock' ? undefined : { display: 'grid', gap: 'inherit', minWidth: 0 }"
        >
          <section v-if="showPinnedTiles" class="portal-pinned portal-pinned--tiles" aria-label="置顶直达">
            <div class="portal-pinned__head">
              <span class="portal-pinned__title">置顶直达</span>
              <span class="portal-pinned__meta">{{ pinnedLinks.length }} 个常驻入口</span>
            </div>
            <div class="portal-pinned__grid">
              <button
                v-for="link in pinnedLinks"
                :key="'pin-' + link.id"
                type="button"
                class="portal-pin-tile"
                :title="link.title"
                @click="openLink(link)"
                @contextmenu.prevent="openContextMenu(link, $event)"
              >
                <span class="portal-pin-tile__icon">
                  <ConfiguredIcon v-if="link.fontIcon" :icon="link.fontIcon" fallback="link" />
                  <PortalSiteIcon v-else :url="link.url" :icon-url="link.iconUrl" :title="link.title" />
                </span>
                <span class="portal-pin-tile__label">{{ link.title }}</span>
              </button>
            </div>
          </section>

          <section
            v-for="category in visibleCategories"
            :id="anchorId(category.id)"
            :key="category.id"
            class="portal-section"
            :data-category-id="category.id"
          >
            <div class="portal-section__head" @contextmenu="openCategoryContextMenu(category, $event)">
              <div class="portal-section__title portal-section__drag">
                <ConfiguredIcon
                  :icon="category.icon"
                  fallback="folder"
                  icon-class="portal-section__icon"
                />
                <h2>{{ category.name }}</h2>
                <span v-if="category.isPrivate" class="portal-section__private" title="私密分类，按 Ctrl+Shift+P 快速隐藏">私密</span>
                <span class="portal-section__count">{{ categoryDisplayLinks(category).length }}</span>
              </div>

              <div
                v-if="category.children.length"
                class="portal-child-tabs"
                :ref="(element) => setChildContainerRef(category.id, element)"
              >
                <button
                  v-if="category.links.length"
                  type="button"
                  class="portal-child-tab"
                  :class="{ 'is-active': activeChildTab(category) === category.id }"
                  :aria-pressed="activeChildTab(category) === category.id"
                  @click="setActiveChildTab(category, category.id)"
                >
                  直属链接
                </button>
                <button
                  v-for="child in category.children"
                  :key="child.id"
                  type="button"
                  class="portal-child-tab"
                  :class="{ 'is-active': activeChildTab(category) === child.id }"
                  :data-category-id="child.id"
                  :title="child.name"
                  :aria-pressed="activeChildTab(category) === child.id"
                  @click="setActiveChildTab(category, child.id)"
                  @contextmenu="openCategoryContextMenu(child, $event)"
                >
                  {{ child.name }}
                </button>
              </div>
              <div class="portal-section__tools">
                <button
                  v-if="categoryDisplayLinks(category).length > 1"
                  type="button"
                  class="portal-section__open-all"
                  :title="`在新标签页打开本组全部 ${categoryDisplayLinks(category).length} 个链接`"
                  @click.stop="openCategoryGroup(category)"
                >
                  <UiIcon name="external" :size="12" />
                  <span>打开本组</span>
                </button>
                <button
                  type="button"
                  class="portal-section__sort"
                  :class="{ 'is-active': linkSortMode === 'hot' }"
                  :aria-pressed="linkSortMode === 'hot'"
                  :title="linkSortMode === 'hot' ? '当前按热度排序，点击恢复默认排序' : '当前为默认排序，点击按热度排序'"
                  @click.stop="toggleLinkSortMode"
                >
                  <span class="portal-section__sort-dot" aria-hidden="true"></span>
                  <span>{{ linkSortMode === 'hot' ? '按热度' : '默认排序' }}</span>
                </button>
                <button
                  v-if="portal?.canEdit"
                  type="button"
                  class="portal-section__more"
                  :aria-expanded="categoryContextMenu.category?.id === category.id"
                  :aria-label="category.name + '的更多操作'"
                  @click.stop="openCategoryContextMenu(category, $event)"
                >
                  <UiIcon name="ellipsis-h" :size="16" />
                </button>
              </div>
            </div>

            <div
              class="portal-grid"
              :ref="(element) => setLinkContainerRef(activeLinkContainerId(category), element)"
            >
              <article
                v-for="link in categoryDisplayLinks(category)"
                :key="link.id"
                class="portal-card"
                :class="{ 'is-pinned': link.isPinned }"
                :data-link-id="link.id"
                @click="openLink(link)"
                @contextmenu.prevent="openContextMenu(link, $event)"
              >
                <button class="portal-card__main" type="button">
                  <span class="portal-card__icon">
                    <ConfiguredIcon v-if="link.fontIcon" :icon="link.fontIcon" fallback="link" />
                    <PortalSiteIcon v-else :url="link.url" :icon-url="link.iconUrl" :title="link.title" />
                    <span
                      v-if="link.standbyUrl"
                      class="portal-card__channel"
                      :class="{ 'is-standby': channelOf(link) === 'standby' }"
                      :title="channelOf(link) === 'standby' ? '当前通道：备用地址' : '当前通道：主地址'"
                    >{{ channelOf(link) === 'standby' ? '备' : '主' }}</span>
                    <span
                      v-if="portal?.canEdit && link.checkStatus === 3"
                      class="portal-card__dead"
                      title="上次巡检不可达 · 建议检查或右键切换备用链"
                      aria-label="链接上次巡检不可达"
                    ></span>
                  </span>

                  <div class="portal-card__copy">
                    <strong :title="link.title">{{ link.title }}</strong>
                    <p :title="cardSubtitle(link)">{{ cardSubtitle(link) }}</p>
                  </div>

                  <span
                    v-if="latencyBadgeMeta(link)"
                    class="portal-card__latency"
                    :data-status="latencyBadgeMeta(link)!.status"
                    :title="latencyBadgeMeta(link)!.title"
                  >{{ latencyBadgeMeta(link)!.text }}</span>

                  <span v-if="link.isPinned" class="portal-card__pin" title="置顶" aria-hidden="true"></span>
                  <span
                    v-if="link.checkStatus === 3"
                    class="portal-card__dead"
                    title="链接可能已失效"
                    role="img"
                    aria-label="链接可能已失效"
                  ></span>
                  <span class="portal-card__arrow" aria-hidden="true">
                    <UiIcon name="external" :size="13" />
                  </span>
                </button>
                <button
                  type="button"
                  class="portal-card__more"
                  :aria-expanded="contextMenu.link?.id === link.id"
                  :aria-label="link.title + '的更多操作'"
                  @click.stop="openContextMenu(link, $event)"
                >
                  <UiIcon name="ellipsis-h" :size="16" />
                </button>
              </article>
            </div>
          </section>
        </div>
      </div>

      <div
        v-if="(footerHtml && portal?.categories.length) || portal?.site.allowSubmissions"
        class="portal-footer-wrap"
      >
        <footer
          v-if="footerHtml && portal?.categories.length"
          class="portal-footer"
          v-html="footerHtml"
        ></footer>
        <button
          v-if="portal?.site.allowSubmissions"
          type="button"
          class="portal-footer__submit"
          @click="submitDialogVisible = true"
        >
          <UiIcon name="plus" :size="12" />
          <span>推荐好站</span>
        </button>
      </div>

      <button
        type="button"
        class="portal-icon-btn portal-back-top"
        :class="{ 'is-visible': scrolledDown }"
        title="返回顶部"
        aria-label="返回顶部"
        @click="scrollToTop"
      >
        <UiIcon name="top" :size="16" />
      </button>

      <nav v-if="navigationLayout === 'dock' && portal?.categories?.length" class="portal-category-dock" aria-label="桌面分类切换">
        <div class="portal-category-dock__inner">
          <button
            type="button"
            class="portal-dock-item"
            :class="{ 'is-active': !selectedTag && dockCategoryId === '' }"
            :aria-pressed="!selectedTag && dockCategoryId === ''"
            @click="selectDockCategory('')"
          >全部</button>
          <button
            v-if="pinnedLinks.length"
            type="button"
            class="portal-dock-item"
            :class="{ 'is-active': !selectedTag && dockCategoryId === '__pinned__' }"
            :aria-pressed="!selectedTag && dockCategoryId === '__pinned__'"
            @click="selectDockCategory('__pinned__')"
          >置顶</button>
          <button
            v-for="category in portal.categories"
            :key="'dock-' + category.id"
            type="button"
            class="portal-dock-item"
            :class="{ 'is-active': !selectedTag && dockCategoryId === category.id }"
            :aria-pressed="!selectedTag && dockCategoryId === category.id"
            @click="selectDockCategory(category.id)"
          >{{ category.name }}</button>
        </div>
      </nav>

      <div v-if="navigationLayout !== 'dock' && portal?.categories?.length && portal?.site.showBottomDock !== false" class="portal-bottom-dock">
        <button
          type="button"
          class="portal-icon-btn"
          :disabled="isDarkLocked"
          :title="isDarkLocked ? '当前主题固定为深色模式' : isDark ? '切换亮色模式' : '切换暗色模式'"
          :aria-label="isDarkLocked ? '当前主题固定为深色模式' : isDark ? '切换亮色模式' : '切换暗色模式'"
          @click="toggleDarkMode"
        >
          <UiIcon :name="isDark ? 'sun' : 'moon'" :size="16" />
        </button>
        <button
          v-if="authStore.isAuthenticated"
          type="button"
          class="portal-icon-btn"
          :title="isPublicView ? '切换到我的视图' : '切换到公共视图'"
          :aria-label="isPublicView ? '切换到我的视图' : '切换到公共视图'"
          @click="setPublicView(!isPublicView)"
        >
          <UiIcon :name="isPublicView ? 'user' : 'globe'" :size="16" />
        </button>
        <template v-if="portal?.canEdit">
          <button
            type="button"
            class="portal-icon-btn"
            title="新增分类"
            aria-label="新增分类"
            @click="openCreateCategory()"
          >
            <UiIcon name="folder-add" :size="16" />
          </button>
          <button
            type="button"
            class="portal-icon-btn"
            title="新增链接"
            aria-label="新增链接"
            @click="openCreateLink()"
          >
            <UiIcon name="plus" :size="16" />
          </button>
          <button
            type="button"
            class="portal-icon-btn"
            title="后台管理"
            aria-label="后台管理"
            @click="openAdmin"
          >
            <UiIcon name="setting" :size="16" />
          </button>
        </template>
        <template v-else-if="!authStore.isAuthenticated">
          <button
            type="button"
            class="portal-icon-btn"
            title="登录"
            aria-label="登录"
            @click="openLoginDialog"
          >
            <UiIcon name="login" :size="16" />
          </button>
        </template>
      </div>
    </main>

    <div
      v-if="contextMenu.visible && contextMenu.link"
      ref="linkMenuRef"
      class="portal-context-menu"
      :style="contextMenuStyle"
      @click.stop
    >
      <button
        type="button"
        class="portal-context-menu__item"
        @click="openLink(contextMenu.link); closeContextMenu()"
      >
        在新标签页打开
      </button>
      <button type="button" class="portal-context-menu__item" @click="copyLink(contextMenu.link)">
        复制链接
      </button>
      <button type="button" class="portal-context-menu__item" @click="showQrCode(contextMenu.link)">
        显示二维码
      </button>
      <button
        v-if="contextMenu.link.standbyUrl"
        type="button"
        class="portal-context-menu__item"
        @click="openLink(contextMenu.link, true); closeContextMenu()"
      >
        用备用链接打开
      </button>
      <template v-if="portal?.canEdit">
        <div class="portal-context-menu__divider" />
        <button
          type="button"
          class="portal-context-menu__item"
          @click="openEditLink(contextMenu.link); closeContextMenu()"
        >
          编辑
        </button>
        <button
          type="button"
          class="portal-context-menu__item is-danger"
          @click="removeLink(contextMenu.link); closeContextMenu()"
        >
          删除
        </button>
      </template>
    </div>

    <div
      v-if="categoryContextMenu.visible && categoryContextMenu.category && portal?.canEdit"
      ref="categoryMenuRef"
      class="portal-context-menu"
      :style="categoryContextMenuStyle"
      @click.stop
    >
      <button
        v-if="!categoryContextMenu.category.parentId"
        type="button"
        class="portal-context-menu__item"
        @click="openCreateCategory(categoryContextMenu.category.id); closeCategoryContextMenu()"
      >
        添加子分类
      </button>
      <button
        type="button"
        class="portal-context-menu__item"
        @click="openCreateLink(categoryContextMenu.category.id); closeCategoryContextMenu()"
      >
        添加链接
      </button>
      <div class="portal-context-menu__divider" />
      <button
        type="button"
        class="portal-context-menu__item"
        @click="openEditCategory(categoryContextMenu.category); closeCategoryContextMenu()"
      >
        编辑分类
      </button>
      <button
        type="button"
        class="portal-context-menu__item is-danger"
        @click="removeCategory(categoryContextMenu.category); closeCategoryContextMenu()"
      >
        删除
      </button>
    </div>

    <CommandPalette
      v-if="paletteLoaded"
      ref="paletteRef"
      v-model="paletteVisible"
      :index="linkIndex"
      :commands="paletteCommands"
      :search-engine-label="currentSearchEngineLabel"
      :channel-of="hasStandbyLinks ? channelOf : undefined"
      :hotkey-ids="hotkeyIds"
      @open="(link, standby) => openLink(link, standby)"
      @copy="copyLinkUrl"
      @search="searchFromPalette"
    />

    <PortalQrDialog
      v-if="qrDialogVisible"
      v-model="qrDialogVisible"
      :url="currentQrLink?.url || ''"
      :title="currentQrLink?.title || ''"
    />

    <PortalCategoryDialog
      v-if="categoryDialogVisible"
      v-model="categoryDialogVisible"
      :category="editingCategory"
      :parent-options="categoryParents"
      :default-parent-id="defaultParentId"
      :submitting="saving"
      @submit="submitCategory"
    />

    <PortalLinkDialog
      v-if="linkDialogVisible"
      v-model="linkDialogVisible"
      :link="editingLink"
      :category-options="categoryOptions"
      :default-category-id="defaultCategoryId"
      :prefill="linkPrefill"
      :submitting="saving"
      :target-tenant-id="getTargetTenantId()"
      @submit="submitLink"
    />

    <LoginDialog
      v-if="loginDialogVisible"
      v-model="loginDialogVisible"
      @success="handleLoginSuccess"
    />

    <PrivacyUnlockDialog
      v-if="privacyDialogVisible"
      v-model="privacyDialogVisible"
      :has-privacy-pin="portal?.hasPrivacyPin"
      @unlocked="handlePrivacyUnlocked"
    />

    <PublicSubmitDialog
      v-if="submitDialogVisible"
      v-model="submitDialogVisible"
      :public-view="isPublicView"
    />
  </div>
</template>
