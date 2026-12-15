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
  Grid2x2,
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

interface NavItem { label: string; to: string; icon: Component }
interface NavSection { title: string; superAdminOnly?: boolean; children: NavItem[] }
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

const allSections: NavSection[] = [
  {
    title: '概览',
    children: [{ label: '工作台概览', to: '/admin', icon: LayoutDashboard }],
  },
  {
    title: '内容管理',
    children: [
      { label: '分类管理', to: '/admin/categories', icon: FolderTree },
      { label: '我的链接', to: '/admin/links', icon: Link2 },
      { label: '书签导入', to: '/admin/import', icon: Upload },
      { label: '书签分享', to: '/admin/share', icon: Share2 },
      { label: '投稿审核', to: '/admin/submissions', icon: Inbox },
      { label: '回收站', to: '/admin/trash', icon: Trash2 },
    ],
  },
  {
    title: '站点与系统',
    children: [
      { label: '站点设置', to: '/admin/site', icon: SlidersHorizontal },
      { label: '主题外观', to: '/admin/themes', icon: Palette },
      { label: '过滤页面', to: '/admin/transition', icon: Filter },
      { label: '数据备份', to: '/admin/backup', icon: HardDriveDownload },
      { label: '扩展 API', to: '/admin/api', icon: KeyRound },
      { label: '安全设置', to: '/admin/security', icon: ShieldCheck },
    ],
  },
  {
    title: '超级管理',
    superAdminOnly: true,
    children: [
      { label: '租户管理', to: '/admin/tenants', icon: Building2 },
      { label: '公共分类', to: '/admin/public-categories', icon: Grid2x2 },
      { label: '公共链接', to: '/admin/public-links', icon: Link2 },
      { label: '公共站点', to: '/admin/public-site', icon: Globe },
      { label: '公共投稿', to: '/admin/public-submissions', icon: Inbox },
      { label: '公共回收站', to: '/admin/public-trash', icon: Trash2 },
      { label: '应用更新', to: '/admin/updates', icon: RefreshCw },
    ],
  },
]

const sections = computed(() => allSections.filter(section => !section.superAdminOnly || authStore.isSuperAdmin))

const normalizedPath = computed(() => route.path.replace(/\/+$/, '') || '/')

const mobileBottomTabs: NavItem[] = [
  { label: '概览', to: '/admin', icon: LayoutDashboard },
  { label: '分类', to: '/admin/categories', icon: FolderTree },
  { label: '链接', to: '/admin/links', icon: Link2 },
  { label: '主题', to: '/admin/themes', icon: Palette },
]

const isOtherMobileRoute = computed(() =>
  !mobileBottomTabs.some(tab => tab.to === normalizedPath.value),
)

function isActive(to: string) {
  return normalizedPath.value === to
}

const current = computed(() => {
  for (const section of allSections) {
    const item = section.children.find(child => child.to === normalizedPath.value)
    if (item) return { section: section.title, title: item.label }
  }
  return { section: '概览', title: '工作台概览' }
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
  router.push('/')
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
        'fixed inset-y-0 left-0 z-50 flex w-[272px] max-w-[85vw] flex-col bg-[#111c1b] text-[#d4e2df] shadow-2xl shadow-black/30 transition-[transform,width] duration-200 ease-out',
        'lg:static lg:z-auto lg:max-w-none lg:translate-x-0 lg:shadow-none',
        sidebarOpen ? 'translate-x-0' : '-translate-x-full',
        isCollapsed ? 'lg:w-[68px]' : 'lg:w-60',
      )"
    >
      <div
        :class="cn(
          'relative flex h-15 shrink-0 items-center gap-2 border-b border-white/[0.07]',
          isCollapsed ? 'justify-center px-0' : 'px-3',
        )"
      >
        <RouterLink
          to="/admin"
          :title="brandTitle"
          :class="cn(
            'group flex min-w-0 items-center gap-3 rounded-xl outline-none transition-colors hover:bg-white/[0.05] focus-visible:ring-2 focus-visible:ring-[#2dd4bf]/60',
            isCollapsed ? 'p-1' : 'flex-1 px-1.5 py-1.5',
          )"
          :aria-label="isCollapsed ? `${brandTitle} 管理后台` : undefined"
        >
          <span
            v-if="brandLogoUrl"
            class="grid size-9 shrink-0 place-items-center overflow-hidden rounded-[10px] bg-white/95 p-1 shadow-[0_0_0_1px_rgba(255,255,255,0.12),0_6px_18px_-8px_rgba(45,212,191,0.6)]"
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
            class="grid size-9 shrink-0 place-items-center rounded-[10px] bg-gradient-to-br from-[#2dd4bf] to-[#0f766e] text-[15px] font-bold tracking-[-0.02em] text-white shadow-[0_0_0_1px_rgba(255,255,255,0.12)_inset,0_6px_18px_-6px_rgba(45,212,191,0.65)]"
          >
            <template v-if="brandLogoText">{{ brandLogoText }}</template>
            <Compass v-else class="size-[19px]" :stroke-width="2" aria-hidden="true" />
          </span>
          <span v-if="!isCollapsed" class="min-w-0 flex-1 leading-tight">
            <span class="block truncate text-[15px] font-semibold tracking-[-0.01em] text-white">{{ brandTitle }}</span>
            <span class="mt-0.5 flex items-center gap-1.5 text-[11px] font-medium text-[#8fb3ac]">
              <span class="size-1.5 shrink-0 rounded-full bg-[#2dd4bf] shadow-[0_0_6px_rgba(45,212,191,0.8)]" aria-hidden="true" />
              管理后台
            </span>
          </span>
        </RouterLink>
        <button
          type="button"
          class="ml-auto grid size-9 shrink-0 cursor-pointer place-items-center rounded-lg text-[#a9c0bb] transition-colors hover:bg-white/[0.06] hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2dd4bf]/60 lg:hidden"
          aria-label="关闭侧栏菜单"
          @click="closeSidebar"
        >
          <X class="size-[18px]" aria-hidden="true" />
        </button>
      </div>

      <nav class="admin-sidebar-scroll flex-1 overflow-y-auto overflow-x-hidden overscroll-contain px-3 pb-4 pt-2">
        <section v-for="(section, index) in sections" :key="section.title" :aria-label="section.title">
          <div
            v-if="!isCollapsed"
            class="px-2.5 pb-1.5 pt-4 text-[11px] font-semibold tracking-[0.08em] text-[#93ada8]"
          >
            {{ section.title }}
          </div>
          <div v-else-if="index > 0" class="mx-2 my-3 h-px bg-white/[0.07]" aria-hidden="true" />
          <div v-else class="h-2" aria-hidden="true" />

          <div class="grid gap-0.5">
            <RouterLink
              v-for="item in section.children"
              :key="item.to"
              :to="item.to"
              :title="isCollapsed ? item.label : undefined"
              :aria-label="isCollapsed ? item.label : undefined"
              :aria-current="isActive(item.to) ? 'page' : undefined"
              :class="cn(
                'group relative flex h-11 items-center gap-3 rounded-lg text-[13.5px] font-medium outline-none transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-[#2dd4bf]/60 lg:h-9 lg:text-[13px]',
                isCollapsed ? 'justify-center px-0' : 'px-2.5',
                isActive(item.to)
                  ? 'bg-[#2dd4bf]/[0.13] text-white shadow-[inset_0_0_0_1px_rgba(45,212,191,0.18)]'
                  : 'text-[#d4e2df] hover:bg-white/[0.06] hover:text-white',
              )"
              @click="sidebarOpen = false"
            >
              <span
                v-if="isActive(item.to)"
                class="absolute inset-y-2 left-0 w-[3px] rounded-r-full bg-[#2dd4bf] shadow-[0_0_10px_rgba(45,212,191,0.6)]"
                aria-hidden="true"
              />
              <component
                :is="item.icon"
                :class="cn(
                  'size-[17px] shrink-0 transition-colors',
                  isActive(item.to) ? 'text-[#2dd4bf] drop-shadow-[0_0_6px_rgba(45,212,191,0.55)]' : 'text-[#9fb9b4] group-hover:text-white',
                )"
                :stroke-width="1.85"
                aria-hidden="true"
              />
              <span v-if="!isCollapsed" class="truncate">{{ item.label }}</span>
            </RouterLink>
          </div>
        </section>
      </nav>

      <div class="hidden shrink-0 border-t border-white/[0.06] p-3 lg:block">
        <button
          type="button"
          :class="cn(
            'flex h-9 w-full cursor-pointer items-center gap-3 rounded-lg text-[13px] font-medium text-[#a9c0bb] transition-colors hover:bg-white/[0.06] hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2dd4bf]/60',
            isCollapsed ? 'justify-center px-0' : 'px-2.5',
          )"
          :aria-label="isCollapsed ? '展开侧栏' : '收起侧栏'"
          :aria-expanded="!isCollapsed"
          aria-controls="admin-navigation"
          :title="isCollapsed ? '展开侧栏' : undefined"
          @click="toggleCollapsed"
        >
          <PanelLeftOpen v-if="isCollapsed" class="size-[17px] shrink-0" aria-hidden="true" />
          <PanelLeftClose v-else class="size-[17px] shrink-0" aria-hidden="true" />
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
