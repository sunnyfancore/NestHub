<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { DropdownMenuItem, DropdownMenuSeparator } from 'reka-ui'
import {
  Building2,
  ChevronDown,
  Compass,
  ExternalLink,
  Filter,
  FolderTree,
  Globe,
  HardDriveDownload,
  Inbox,
  Key,
  KeyRound,
  LayoutDashboard,
  Link2,
  LogOut,
  Menu,
  Palette,
  PanelLeftClose,
  PanelLeftOpen,
  RefreshCw,
  Share2,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  Upload,
  User,
  X,
} from 'lucide-vue-next'
import { getSiteSettings } from '@/api/site'
import ChangePasswordDialog from '@/components/portal/ChangePasswordDialog.vue'
import { UiBadge, UiButton, UiDropdown } from '@/components/ui'
import { ensureFontAwesome } from '@/composables/useFontAwesome'
import { hasOpenDialog, useSidebarKeyboard } from '@/composables/useSidebarKeyboard'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth'
import type { PortalSite } from '@/types/models'
import '@/styles/admin.css'

interface NavItem {
  label: string
  to: string
  publicTo?: string
  icon: Component
}
interface NavSection {
  title: string
  superAdminOnly?: boolean
  children: NavItem[]
}
interface ResolvedNavItem {
  label: string
  to: string
  icon: Component
  isPublicScoped: boolean
}
interface ResolvedNavSection {
  title: string
  children: ResolvedNavItem[]
}
/** 左上角品牌区展示的站点信息（与前台站点设置同源）。 */
type SiteBrand = Pick<PortalSite, 'title' | 'logoText' | 'logoUrl'>

const COLLAPSE_KEY = 'nesthub.admin.sidebar-collapsed'
const PORTAL_CACHE_KEY = 'nesthub-portal-cache'
const SITE_UPDATED_EVENT = 'nesthub-site-updated'
const DESKTOP_QUERY = '(min-width: 1024px)'

const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const sidebarOpen = ref(false)
const sidebarRef = ref<HTMLElement | null>(null)
let sidebarTrigger: HTMLButtonElement | null = null
const adminContentRef = ref<HTMLElement | null>(null)
const changePasswordVisible = ref(false)
const collapsed = ref(readCollapsed())
const isDesktop = ref(typeof window !== 'undefined' && window.matchMedia(DESKTOP_QUERY).matches)
/** 仅桌面端允许收起为图标栏，移动抽屉始终展示完整文字。 */
const isCollapsed = computed(() => collapsed.value && isDesktop.value)

useSidebarKeyboard(sidebarOpen, sidebarRef, 1023)

function readCollapsed() {
  try {
    return localStorage.getItem(COLLAPSE_KEY) === '1'
  } catch {
    return false
  }
}

function toggleCollapsed() {
  collapsed.value = !collapsed.value
  try {
    localStorage.setItem(COLLAPSE_KEY, collapsed.value ? '1' : '0')
  } catch {
    // 存储不可用时仅保留本次会话状态。
  }
}

/** 读取前台缓存中的本人站点信息，作为品牌区首屏占位；公共视图缓存属于公共租户，不使用。 */
function readCachedBrand(): SiteBrand | null {
  try {
    const cached = JSON.parse(localStorage.getItem(PORTAL_CACHE_KEY) || 'null')
    const site = cached?.publicView === false ? cached.data?.site : null
    return site ? { title: site.title, logoText: site.logoText, logoUrl: site.logoUrl } : null
  } catch {
    return null
  }
}

const siteBrand = ref<SiteBrand | null>(readCachedBrand())
const brandLogoFailed = ref(false)
const brandTitle = computed(() => siteBrand.value?.title?.trim() || 'NestHub')
const brandLogoUrl = computed(() => (brandLogoFailed.value ? '' : siteBrand.value?.logoUrl?.trim() || ''))
/** Logo 文字最多取两个字符，保证在徽标内清晰可读。 */
const brandLogoText = computed(() => Array.from(siteBrand.value?.logoText?.trim() || '').slice(0, 2).join(''))

function applyBrand(next: Partial<SiteBrand>) {
  const merged = { ...(siteBrand.value || { title: '', logoText: '' }), ...next } as SiteBrand
  if (merged.logoUrl !== siteBrand.value?.logoUrl) brandLogoFailed.value = false
  siteBrand.value = merged
}

let brandRequest = 0
async function loadBrand() {
  const request = ++brandRequest
  if (!authStore.token) return
  try {
    const site = await getSiteSettings()
    if (request === brandRequest) applyBrand({ title: site.title, logoText: site.logoText, logoUrl: site.logoUrl })
  } catch {
    // 品牌信息仅用于展示，失败时保留缓存或默认品牌。
  }
}

function handleSiteUpdated(event: Event) {
  const detail = (event as CustomEvent<Partial<SiteBrand>>).detail
  if (!detail) return
  brandRequest++
  applyBrand(Object.fromEntries(Object.entries(detail).filter(([, value]) => value !== undefined)))
}

watch(() => authStore.token, (token, previous) => {
  if (token === previous) return
  siteBrand.value = null
  void loadBrand()
})

function toggleSidebar(event: MouseEvent) {
  if (!sidebarOpen.value) sidebarTrigger = event.currentTarget as HTMLButtonElement
  sidebarOpen.value = !sidebarOpen.value
}

function closeSidebar() {
  sidebarOpen.value = false
}

// 包括点击导航项和路由变化引起的关闭，都回到本次打开抽屉的按钮。
watch(sidebarOpen, open => {
  if (open) return
  if (!isDesktop.value && !hasOpenDialog()) sidebarTrigger?.focus()
  sidebarTrigger = null
}, { flush: 'post' })

function handleSidebarEscape(event: KeyboardEvent) {
  if (event.key === 'Escape' && sidebarOpen.value && !hasOpenDialog()) closeSidebar()
}

let desktopMedia: MediaQueryList | null = null
function handleMediaChange(event: MediaQueryListEvent) {
  isDesktop.value = event.matches
  if (event.matches) sidebarOpen.value = false
}

watch(() => route.fullPath, async () => {
  sidebarOpen.value = false
  await nextTick()
  adminContentRef.value?.scrollTo({ top: 0 })
})

onMounted(() => {
  void ensureFontAwesome().catch(() => {})
  if (authStore.token && !authStore.user) {
    void authStore.loadProfile().catch(() => {})
  }
  document.documentElement.dataset.adminWorkspace = 'true'
  void loadBrand()
  window.addEventListener(SITE_UPDATED_EVENT, handleSiteUpdated)
  window.addEventListener('keydown', handleSidebarEscape)
  desktopMedia = window.matchMedia(DESKTOP_QUERY)
  isDesktop.value = desktopMedia.matches
  desktopMedia.addEventListener('change', handleMediaChange)
})

onBeforeUnmount(() => {
  delete document.documentElement.dataset.adminWorkspace
  brandRequest++
  window.removeEventListener(SITE_UPDATED_EVENT, handleSiteUpdated)
  window.removeEventListener('keydown', handleSidebarEscape)
  desktopMedia?.removeEventListener('change', handleMediaChange)
})

const PERSONAL_TO_PUBLIC: Record<string, string> = {
  '/admin': '/admin/public-dashboard',
  '/admin/categories': '/admin/public-categories',
  '/admin/links': '/admin/public-links',
  '/admin/site': '/admin/public-site',
  '/admin/themes': '/admin/public-themes',
  '/admin/transition': '/admin/public-transition',
  '/admin/import': '/admin/public-import',
  '/admin/submissions': '/admin/public-submissions',
  '/admin/trash': '/admin/public-trash',
}
const PUBLIC_TO_PERSONAL: Record<string, string> = Object.fromEntries(
  Object.entries(PERSONAL_TO_PUBLIC).map(([personal, pub]) => [pub, personal]),
)

const overviewItem: NavItem = { label: '工作台概览', to: '/admin', publicTo: '/admin/public-dashboard', icon: LayoutDashboard }

const allSections: NavSection[] = [
  {
    title: '内容管理',
    children: [
      { label: '分类管理', to: '/admin/categories', publicTo: '/admin/public-categories', icon: FolderTree },
      { label: '链接管理', to: '/admin/links', publicTo: '/admin/public-links', icon: Link2 },
      { label: '书签分享', to: '/admin/share', icon: Share2 },
      { label: '投稿审核', to: '/admin/submissions', publicTo: '/admin/public-submissions', icon: Inbox },
      { label: '回收站', to: '/admin/trash', publicTo: '/admin/public-trash', icon: Trash2 },
    ],
  },
  {
    title: '站点与外观',
    children: [
      { label: '站点设置', to: '/admin/site', publicTo: '/admin/public-site', icon: SlidersHorizontal },
      { label: '主题外观', to: '/admin/themes', publicTo: '/admin/public-themes', icon: Palette },
      { label: '过滤页面', to: '/admin/transition', publicTo: '/admin/public-transition', icon: Filter },
    ],
  },
  {
    title: '数据与安全',
    children: [
      { label: '书签导入', to: '/admin/import', publicTo: '/admin/public-import', icon: Upload },
      { label: '数据备份', to: '/admin/backup', icon: HardDriveDownload },
      { label: '扩展 API', to: '/admin/api', icon: KeyRound },
      { label: '安全设置', to: '/admin/security', icon: ShieldCheck },
    ],
  },
  {
    title: '系统管理',
    superAdminOnly: true,
    children: [
      { label: '租户管理', to: '/admin/tenants', icon: Building2 },
      { label: '应用更新', to: '/admin/updates', icon: RefreshCw },
    ],
  },
]

const normalizedPath = computed(() => route.path.replace(/\/+$/, '') || '/')
const isPublicRoute = computed(() => Boolean(PUBLIC_TO_PERSONAL[normalizedPath.value]))
const spaceMode = ref<'personal' | 'public'>(isPublicRoute.value ? 'public' : 'personal')

watch(normalizedPath, (path) => {
  if (PUBLIC_TO_PERSONAL[path]) {
    spaceMode.value = 'public'
  } else if (PERSONAL_TO_PUBLIC[path]) {
    spaceMode.value = 'personal'
  }
})

watch(() => authStore.isSuperAdmin, (isSuper) => {
  if (!isSuper) spaceMode.value = 'personal'
})

function switchSpace(next: 'personal' | 'public') {
  if (!authStore.isSuperAdmin) return
  spaceMode.value = next
  const path = normalizedPath.value
  if (next === 'public') {
    const mapped = PERSONAL_TO_PUBLIC[path]
    if (mapped) {
      void router.push(mapped)
    } else if (!PUBLIC_TO_PERSONAL[path]) {
      void router.push('/admin/public-links')
    }
  } else {
    const mapped = PUBLIC_TO_PERSONAL[path]
    if (mapped) {
      void router.push(mapped)
    }
  }
}

const isPublicSpace = computed(() => authStore.isSuperAdmin && spaceMode.value === 'public')

const sections = computed<ResolvedNavSection[]>(() =>
  allSections
    .filter(section => !section.superAdminOnly || authStore.isSuperAdmin)
    .map(section => ({
      title: section.title,
      children: section.children.map(item => {
        const usePublic = isPublicSpace.value && Boolean(item.publicTo)
        return {
          label: item.label,
          to: usePublic ? item.publicTo! : item.to,
          icon: item.icon,
          isPublicScoped: usePublic,
        }
      }),
    })),
)

const resolvedOverviewTo = computed(() =>
  isPublicSpace.value && overviewItem.publicTo ? overviewItem.publicTo : overviewItem.to,
)

const mobileBottomTabs = computed<NavItem[]>(() => [
  { label: '概览', to: resolvedOverviewTo.value, icon: LayoutDashboard },
  { label: '分类', to: isPublicSpace.value ? '/admin/public-categories' : '/admin/categories', icon: FolderTree },
  { label: '链接', to: isPublicSpace.value ? '/admin/public-links' : '/admin/links', icon: Link2 },
  { label: '站点', to: isPublicSpace.value ? '/admin/public-site' : '/admin/site', icon: SlidersHorizontal },
])

const isOtherMobileRoute = computed(() =>
  !mobileBottomTabs.value.some(tab => tab.to === normalizedPath.value),
)

function isActive(to: string) {
  return normalizedPath.value === to
}

const current = computed(() => {
  if (normalizedPath.value === overviewItem.to) {
    return { section: '概览', title: overviewItem.label, isPublic: false }
  }
  if (overviewItem.publicTo && normalizedPath.value === overviewItem.publicTo) {
    return { section: '公共空间', title: overviewItem.label, isPublic: true }
  }
  for (const section of allSections) {
    for (const child of section.children) {
      if (child.to === normalizedPath.value) {
        return { section: section.title, title: child.label, isPublic: false }
      }
      if (child.publicTo && child.publicTo === normalizedPath.value) {
        return { section: '公共空间', title: child.label, isPublic: true }
      }
    }
  }
  return { section: '概览', title: '工作台概览', isPublic: false }
})

const displayName = computed(() => authStore.user?.displayName || '管理员')
const tenantName = computed(() => authStore.tenant?.name?.trim() || '')
/** 租户名为空或与用户名相同时不再重复展示租户胶囊。 */
const showTenant = computed(() => !!tenantName.value && tenantName.value !== displayName.value)
const avatarInitial = computed(() => {
  const source = (authStore.user?.displayName || authStore.user?.email || 'N').trim()
  return (Array.from(source)[0] || 'N').toUpperCase()
})

function goPortal() {
  router.push(isPublicSpace.value ? { path: '/', query: { view: 'public' } } : '/')
}

function logout() {
  authStore.clear()
  router.push('/login')
}

const menuItemClass =
  'flex h-9 cursor-pointer select-none items-center gap-2.5 rounded-lg px-2.5 text-[13px] font-medium text-[var(--ui-text)] outline-none transition-colors data-[highlighted]:bg-[var(--ui-hover)]'
</script>

<template>
  <div class="admin-shell flex h-dvh overflow-hidden bg-[var(--ui-canvas)] text-[var(--ui-text)] antialiased">
    <Transition name="admin-fade">
      <div
        v-if="sidebarOpen"
        class="fixed inset-0 z-40 bg-[var(--ui-scrim)] backdrop-blur-[2px] lg:hidden"
        aria-hidden="true"
        @click="closeSidebar"
      />
    </Transition>

    <!-- Sidebar -->
    <aside
      id="admin-navigation"
      ref="sidebarRef"
      aria-label="后台导航"
      :inert="!isDesktop && !sidebarOpen"
      :class="cn(
        'fixed inset-y-0 left-0 z-50 flex w-[264px] max-w-[85vw] flex-col border-r border-[var(--ui-border)] bg-[var(--ui-surface)] text-[var(--ui-text)] shadow-xl shadow-slate-900/10 transition-[transform,width] duration-200 ease-out',
        'lg:static lg:z-auto lg:max-w-none lg:translate-x-0 lg:shadow-none',
        sidebarOpen ? 'translate-x-0' : '-translate-x-full',
        isCollapsed ? 'lg:w-[68px]' : 'lg:w-[236px]',
      )"
    >
      <div
        :class="cn(
          'relative flex h-15 shrink-0 items-center gap-2 border-b border-[var(--ui-border)]',
          isCollapsed ? 'justify-center px-0' : 'px-3.5',
        )"
      >
        <RouterLink
          to="/admin"
          :title="brandTitle"
          :class="cn(
            'group flex min-w-0 items-center gap-2.5 rounded-xl outline-none transition-colors hover:bg-[var(--ui-hover)] focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
            isCollapsed ? 'p-1' : 'flex-1 px-1.5 py-1.5',
          )"
          :aria-label="isCollapsed ? `${brandTitle} 管理后台` : undefined"
        >
          <span
            v-if="brandLogoUrl"
            class="grid size-8 shrink-0 place-items-center overflow-hidden rounded-[9px] border border-[var(--ui-border)] bg-[var(--ui-bg)] p-1 shadow-2xs"
          >
            <img
              :src="brandLogoUrl"
              alt=""
              class="size-full object-contain"
              decoding="async"
              @error="brandLogoFailed = true"
            />
          </span>
          <span
            v-else
            class="grid size-8 shrink-0 place-items-center rounded-[9px] bg-gradient-to-br from-[#14b8a6] to-[#0f766e] text-[14px] font-bold tracking-[-0.02em] text-white shadow-xs"
          >
            <template v-if="brandLogoText">{{ brandLogoText }}</template>
            <Compass v-else class="size-[17px]" :stroke-width="2" aria-hidden="true" />
          </span>
          <span v-if="!isCollapsed" class="min-w-0 flex-1 leading-tight">
            <span class="block truncate text-[14.5px] font-semibold tracking-[-0.01em] text-[var(--ui-text)]">{{ brandTitle }}</span>
            <span class="mt-0.5 flex items-center gap-1.5 text-[11px] font-medium text-[var(--ui-text-subtle)]">
              <span class="size-1.5 shrink-0 rounded-full bg-[var(--ui-accent)]" aria-hidden="true" />
              管理后台
            </span>
          </span>
        </RouterLink>
        <button
          type="button"
          class="ml-auto grid size-8 shrink-0 cursor-pointer place-items-center rounded-lg text-[var(--ui-text-subtle)] transition-colors hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] lg:hidden"
          aria-label="关闭侧栏菜单"
          @click="closeSidebar"
        >
          <X class="size-[18px]" aria-hidden="true" />
        </button>
      </div>

      <!-- SuperAdmin 空间切换器：取代 5 条重复的「公共*」菜单项 -->
      <div
        v-if="authStore.isSuperAdmin"
        :class="cn('shrink-0 border-b border-[var(--ui-border)]', isCollapsed ? 'px-2.5 py-2.5' : 'px-3 py-2.5')"
      >
        <button
          v-if="isCollapsed"
          type="button"
          :title="isPublicSpace ? '当前：公共空间（点击切回我的空间）' : '当前：我的空间（点击切换到公共空间）'"
          :aria-label="isPublicSpace ? '切换到我的空间' : '切换到公共空间'"
          :class="cn(
            'relative mx-auto grid size-9 cursor-pointer place-items-center rounded-lg border transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
            isPublicSpace
              ? 'border-[color-mix(in_srgb,var(--ui-accent)_35%,var(--ui-border))] bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]'
              : 'border-[var(--ui-border)] bg-[var(--ui-subtle)] text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]',
          )"
          @click="switchSpace(isPublicSpace ? 'personal' : 'public')"
        >
          <Globe v-if="isPublicSpace" class="size-4" aria-hidden="true" />
          <User v-else class="size-4" aria-hidden="true" />
        </button>
        <div
          v-else
          role="group"
          aria-label="管理空间切换"
          class="grid grid-cols-2 gap-1 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-0.5"
        >
          <button
            type="button"
            :aria-pressed="!isPublicSpace"
            :class="cn(
              'flex h-7 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] text-xs font-medium transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
              !isPublicSpace
                ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-text)] shadow-2xs'
                : 'text-[var(--ui-text-subtle)] hover:text-[var(--ui-text)]',
            )"
            @click="switchSpace('personal')"
          >
            <User class="size-3.5" aria-hidden="true" />
            <span>我的空间</span>
          </button>
          <button
            type="button"
            :aria-pressed="isPublicSpace"
            :class="cn(
              'flex h-7 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] text-xs font-medium transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
              isPublicSpace
                ? 'bg-[var(--ui-accent)] font-semibold text-white shadow-2xs'
                : 'text-[var(--ui-text-subtle)] hover:text-[var(--ui-text)]',
            )"
            @click="switchSpace('public')"
          >
            <Globe class="size-3.5" aria-hidden="true" />
            <span>公共空间</span>
          </button>
        </div>
      </div>

      <nav class="admin-sidebar-scroll flex-1 overflow-y-auto overflow-x-hidden overscroll-contain px-2.5 pb-3 pt-2.5">
        <!-- 置顶工作台概览 -->
        <RouterLink
          :to="resolvedOverviewTo"
          :title="isCollapsed ? (isPublicSpace ? `公共 · ${overviewItem.label}` : overviewItem.label) : undefined"
          :aria-label="isCollapsed ? overviewItem.label : undefined"
          :aria-current="isActive(resolvedOverviewTo) ? 'page' : undefined"
          :class="cn(
            'group relative flex h-10 items-center gap-2.5 rounded-lg text-[13.5px] font-medium outline-none transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] lg:h-9 lg:text-[13px]',
            isCollapsed ? 'justify-center px-0' : 'px-2.5',
            isActive(resolvedOverviewTo)
              ? 'bg-[var(--ui-accent-soft)] font-semibold text-[var(--ui-accent)]'
              : 'text-[var(--ui-text-muted)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)]',
          )"
          @click="sidebarOpen = false"
        >
          <span
            v-if="isActive(resolvedOverviewTo)"
            class="absolute inset-y-2 left-0 w-[3px] rounded-r-full bg-[var(--ui-accent)]"
            aria-hidden="true"
          />
          <component
            :is="overviewItem.icon"
            :class="cn(
              'size-[16px] shrink-0 transition-colors',
              isActive(resolvedOverviewTo) ? 'text-[var(--ui-accent)]' : 'text-[var(--ui-text-subtle)] group-hover:text-[var(--ui-text)]',
            )"
            :stroke-width="1.9"
            aria-hidden="true"
          />
          <span v-if="!isCollapsed" class="min-w-0 flex-1 truncate">{{ overviewItem.label }}</span>
          <span
            v-if="!isCollapsed && isPublicSpace"
            :class="cn(
              'shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium leading-none',
              isActive(resolvedOverviewTo)
                ? 'bg-[var(--ui-accent)]/15 text-[var(--ui-accent)]'
                : 'bg-[var(--ui-subtle)] text-[var(--ui-text-subtle)]',
            )"
          >公共</span>
        </RouterLink>

        <section v-for="section in sections" :key="section.title" :aria-label="section.title">
          <div
            v-if="!isCollapsed"
            class="px-2.5 pb-1 pt-3.5 text-[11px] font-semibold tracking-[0.06em] text-[var(--ui-text-subtle)]/80"
          >
            {{ section.title }}
          </div>
          <div v-else class="mx-2 my-2.5 h-px bg-[var(--ui-border)]" aria-hidden="true" />

          <div class="grid gap-0.5">
            <RouterLink
              v-for="item in section.children"
              :key="item.to"
              :to="item.to"
              :title="isCollapsed ? (item.isPublicScoped ? `公共 · ${item.label}` : item.label) : undefined"
              :aria-label="isCollapsed ? item.label : undefined"
              :aria-current="isActive(item.to) ? 'page' : undefined"
              :class="cn(
                'group relative flex h-10 items-center gap-2.5 rounded-lg text-[13.5px] font-medium outline-none transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] lg:h-[34px] lg:text-[13px]',
                isCollapsed ? 'justify-center px-0' : 'px-2.5',
                isActive(item.to)
                  ? 'bg-[var(--ui-accent-soft)] font-semibold text-[var(--ui-accent)]'
                  : 'text-[var(--ui-text-muted)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)]',
              )"
              @click="sidebarOpen = false"
            >
              <span
                v-if="isActive(item.to)"
                class="absolute inset-y-1.5 left-0 w-[3px] rounded-r-full bg-[var(--ui-accent)]"
                aria-hidden="true"
              />
              <component
                :is="item.icon"
                :class="cn(
                  'size-[16px] shrink-0 transition-colors',
                  isActive(item.to) ? 'text-[var(--ui-accent)]' : 'text-[var(--ui-text-subtle)] group-hover:text-[var(--ui-text)]',
                )"
                :stroke-width="1.85"
                aria-hidden="true"
              />
              <span v-if="!isCollapsed" class="min-w-0 flex-1 truncate">{{ item.label }}</span>
              <span
                v-if="!isCollapsed && item.isPublicScoped"
                :class="cn(
                  'shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium leading-none',
                  isActive(item.to)
                    ? 'bg-[var(--ui-accent)]/15 text-[var(--ui-accent)]'
                    : 'bg-[var(--ui-subtle)] text-[var(--ui-text-subtle)]',
                )"
              >公共</span>
            </RouterLink>
          </div>
        </section>
      </nav>

      <div class="hidden shrink-0 border-t border-[var(--ui-border)] p-2.5 lg:block">
        <button
          type="button"
          :class="cn(
            'flex h-8.5 w-full cursor-pointer items-center gap-2.5 rounded-lg text-[12.5px] font-medium text-[var(--ui-text-subtle)] transition-colors hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
            isCollapsed ? 'justify-center px-0' : 'px-2.5',
          )"
          :aria-label="isCollapsed ? '展开侧栏' : '收起侧栏'"
          :aria-expanded="!isCollapsed"
          aria-controls="admin-navigation"
          :title="isCollapsed ? '展开侧栏' : undefined"
          @click="toggleCollapsed"
        >
          <PanelLeftOpen v-if="isCollapsed" class="size-[16px] shrink-0" aria-hidden="true" />
          <PanelLeftClose v-else class="size-[16px] shrink-0" aria-hidden="true" />
          <span v-if="!isCollapsed">收起侧栏</span>
        </button>
      </div>
    </aside>

    <!-- Main column: one scroll container so the translucent topbar floats over content. -->
    <div ref="adminContentRef" class="admin-scroll relative flex min-w-0 flex-1 flex-col overflow-y-auto overflow-x-hidden">
      <header
        class="sticky top-0 z-30 flex h-14 shrink-0 items-center gap-3 border-b border-[var(--ui-border)] bg-[color-mix(in_srgb,var(--ui-canvas)_84%,transparent)] px-3.5 backdrop-blur-md backdrop-saturate-150 sm:px-6 lg:h-15 lg:px-8"
      >
        <button
          type="button"
          class="-ml-1 grid size-9 shrink-0 cursor-pointer place-items-center rounded-lg text-[var(--ui-text-muted)] transition-colors hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] lg:hidden"
          aria-label="打开侧栏菜单"
          aria-controls="admin-navigation"
          :aria-expanded="sidebarOpen"
          @click="toggleSidebar"
        >
          <Menu class="size-5" aria-hidden="true" />
        </button>

        <nav aria-label="面包屑" class="min-w-0 flex-1">
          <ol class="flex min-w-0 items-center gap-1.5 text-[13px]">
            <li class="hidden shrink-0 sm:block">
              <RouterLink
                to="/admin"
                class="rounded text-[var(--ui-text-subtle)] transition-colors hover:text-[var(--ui-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]"
              >
                工作台
              </RouterLink>
            </li>
            <li class="hidden shrink-0 text-[var(--ui-border-strong)] sm:block" aria-hidden="true">/</li>
            <li class="hidden shrink-0 text-[var(--ui-text-subtle)] md:block">{{ current.section }}</li>
            <li class="hidden shrink-0 text-[var(--ui-border-strong)] md:block" aria-hidden="true">/</li>
            <li class="min-w-0 truncate font-semibold text-[var(--ui-text)]" aria-current="page">{{ current.title }}</li>
            <li v-if="current.isPublic" class="hidden shrink-0 sm:block">
              <UiBadge variant="accent" class="ml-1 px-2 py-0 text-[11px] leading-5">
                <Globe class="size-3" aria-hidden="true" />公共空间
              </UiBadge>
            </li>
          </ol>
        </nav>

        <div class="flex shrink-0 items-center gap-2">
          <div
            v-if="showTenant"
            class="hidden h-8 max-w-[220px] items-center gap-1.5 rounded-full border border-[var(--ui-border)] bg-[var(--ui-bg)] pl-2.5 pr-1 text-xs text-[var(--ui-text-muted)] shadow-2xs md:inline-flex"
            :title="`当前租户：${tenantName}`"
          >
            <Building2 class="size-3.5 shrink-0 text-[var(--ui-text-subtle)]" aria-hidden="true" />
            <span :class="cn('truncate', authStore.isSuperAdmin ? 'pr-0.5' : 'pr-1.5')">{{ tenantName }}</span>
            <UiBadge v-if="authStore.isSuperAdmin" variant="accent" class="px-2 py-0 text-[11px] leading-5">
              <ShieldCheck class="size-3" aria-hidden="true" />超管
            </UiBadge>
          </div>
          <UiBadge
            v-else-if="authStore.isSuperAdmin"
            variant="accent"
            class="hidden h-7 px-2.5 py-0 text-[11px] leading-5 md:inline-flex"
            title="超级管理员"
          >
            <ShieldCheck class="size-3" aria-hidden="true" />超管
          </UiBadge>

          <UiButton variant="outline" size="sm" aria-label="前台首页" @click="goPortal">
            <ExternalLink class="size-3.5" aria-hidden="true" />
            <span class="hidden sm:inline">前台首页</span>
          </UiButton>

          <UiDropdown align="end" content-class="w-64">
            <template #trigger>
              <button
                type="button"
                class="flex h-9 cursor-pointer items-center gap-2 rounded-full border border-transparent p-1 transition-colors hover:bg-[var(--ui-hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] data-[state=open]:bg-[var(--ui-hover)] md:pr-2.5"
                aria-label="账户菜单"
              >
                <span class="grid size-7 shrink-0 place-items-center rounded-full bg-gradient-to-br from-[#14b8a6] to-[#0f766e] text-xs font-semibold text-white ring-2 ring-white">
                  {{ avatarInitial }}
                </span>
                <span class="hidden max-w-[120px] truncate text-[13px] font-medium text-[var(--ui-text)] md:block">{{ displayName }}</span>
                <ChevronDown class="hidden size-3.5 text-[var(--ui-text-subtle)] md:block" aria-hidden="true" />
              </button>
            </template>

            <div class="flex items-center gap-3 px-2.5 pb-2.5 pt-2">
              <span class="grid size-9 shrink-0 place-items-center rounded-full bg-gradient-to-br from-[#14b8a6] to-[#0f766e] text-sm font-semibold text-white">
                {{ avatarInitial }}
              </span>
              <div class="min-w-0 flex-1">
                <p class="flex min-w-0 items-center gap-1.5">
                  <span class="truncate text-sm font-semibold text-[var(--ui-text)]">{{ displayName }}</span>
                  <UiBadge v-if="authStore.isSuperAdmin && !showTenant" variant="accent" class="shrink-0 px-1.5 py-0 text-[11px] leading-5">超管</UiBadge>
                </p>
                <p v-if="authStore.user?.email" class="truncate text-xs text-[var(--ui-text-subtle)]">{{ authStore.user.email }}</p>
              </div>
            </div>
            <div v-if="showTenant" class="mx-1 mb-1.5 flex items-center gap-1.5 rounded-lg bg-[var(--ui-subtle)] px-2.5 py-2 text-xs text-[var(--ui-text-muted)]">
              <Building2 class="size-3.5 shrink-0 text-[var(--ui-text-subtle)]" aria-hidden="true" />
              <span class="min-w-0 flex-1 truncate">{{ tenantName }}</span>
              <UiBadge v-if="authStore.isSuperAdmin" variant="accent" class="px-2 py-0 text-[11px] leading-5">超管</UiBadge>
            </div>
            <DropdownMenuSeparator class="-mx-1.5 my-1 h-px bg-[var(--ui-border)]" />
            <DropdownMenuItem :class="menuItemClass" @select="changePasswordVisible = true">
              <Key class="size-4 text-[var(--ui-text-subtle)]" aria-hidden="true" />
              修改密码
            </DropdownMenuItem>
            <DropdownMenuItem
              :class="cn(menuItemClass, 'text-[var(--ui-danger)] data-[highlighted]:bg-[var(--ui-danger-soft)]')"
              @select="logout"
            >
              <LogOut class="size-4" aria-hidden="true" />
              退出登录
            </DropdownMenuItem>
          </UiDropdown>
        </div>
      </header>

      <main class="admin-content flex flex-1 flex-col px-3.5 pb-[calc(5.25rem+env(safe-area-inset-bottom,0px))] pt-4 sm:px-6 sm:pt-6 lg:px-8 lg:py-8">
        <div class="mx-auto flex w-full max-w-[1600px] flex-1 flex-col">
          <RouterView />
        </div>
      </main>
    </div>

    <!-- Mobile & Tablet bottom tab bar -->
    <nav
      aria-label="后台快捷导航"
      class="fixed inset-x-0 bottom-0 z-30 border-t border-[var(--ui-border)] bg-[color-mix(in_srgb,var(--ui-bg)_92%,transparent)] pb-[env(safe-area-inset-bottom,0px)] shadow-[0_-4px_20px_-8px_rgba(15,23,42,0.08)] backdrop-blur-lg backdrop-saturate-150 lg:hidden"
    >
      <div class="grid h-15 grid-cols-5 items-stretch px-1">
        <RouterLink
          v-for="tab in mobileBottomTabs"
          :key="tab.to"
          :to="tab.to"
          :aria-current="isActive(tab.to) ? 'page' : undefined"
          :class="cn(
            'flex flex-col items-center justify-center gap-0.5 rounded-xl text-[11px] font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
            isActive(tab.to) ? 'text-[var(--ui-accent)] font-semibold' : 'text-[var(--ui-text-subtle)] hover:text-[var(--ui-text)]',
          )"
        >
          <span
            :class="cn(
              'grid h-7 w-11 place-items-center rounded-full transition-colors',
              isActive(tab.to) ? 'bg-[var(--ui-accent-soft)]' : 'bg-transparent',
            )"
          >
            <component :is="tab.icon" class="size-[18px]" :stroke-width="isActive(tab.to) ? 2.2 : 1.85" aria-hidden="true" />
          </span>
          <span class="leading-none">{{ tab.label }}</span>
        </RouterLink>

        <button
          type="button"
          aria-label="更多菜单"
          aria-controls="admin-navigation"
          :aria-expanded="sidebarOpen"
          :class="cn(
            'flex cursor-pointer flex-col items-center justify-center gap-0.5 rounded-xl text-[11px] font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
            sidebarOpen || isOtherMobileRoute ? 'text-[var(--ui-accent)] font-semibold' : 'text-[var(--ui-text-subtle)] hover:text-[var(--ui-text)]',
          )"
          @click="toggleSidebar"
        >
          <span
            :class="cn(
              'grid h-7 w-11 place-items-center rounded-full transition-colors',
              sidebarOpen || isOtherMobileRoute ? 'bg-[var(--ui-accent-soft)]' : 'bg-transparent',
            )"
          >
            <Menu class="size-[18px]" :stroke-width="sidebarOpen || isOtherMobileRoute ? 2.2 : 1.85" aria-hidden="true" />
          </span>
          <span class="leading-none">更多</span>
        </button>
      </div>
    </nav>

    <ChangePasswordDialog v-model="changePasswordVisible" />
  </div>
</template>
