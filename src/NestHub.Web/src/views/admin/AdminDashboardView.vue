<script setup lang="ts">
import { computed, ref, watch, type Component } from 'vue'
import { useRoute } from 'vue-router'
import {
  Activity,
  ArrowRight,
  ArrowUpRight,
  Building2,
  CloudUpload,
  ExternalLink,
  Flame,
  FolderTree,
  HardDriveDownload,
  ImageOff,
  Inbox,
  Link2,
  Palette,
  Server,
  Share2,
  ShieldCheck,
  Sparkles,
  Trash2,
  Upload,
} from 'lucide-vue-next'
import { getAppInfo, getDashboardSummary, type AppInfo } from '@/api/app'
import AdminLoadNotice from '@/components/admin/AdminLoadNotice.vue'
import { UiBadge, UiButton, UiSpinner } from '@/components/ui'
import { useAuthStore } from '@/stores/auth'
import type { DashboardSummary } from '@/types/models'

interface KpiCard { label: string; value: string; hint: string; icon: Component; to: string; tone: 'accent' | 'slate'; numeric: boolean }
interface QuickAction { title: string; description: string; to: string; icon: Component }

const route = useRoute()
const authStore = useAuthStore()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)
const isPublicSpace = computed(() => Boolean(targetTenantId.value))
let loadSeq = 0

const loading = ref(false)
const appInfo = ref<AppInfo | null>(null)
const summary = ref<DashboardSummary | null>(null)
const loadError = ref('')

async function load() {
  const seq = ++loadSeq
  const tenant = targetTenantId.value
  loading.value = true
  loadError.value = ''

  try {
    const [info, cockpit] = await Promise.all([
      getAppInfo(tenant),
      getDashboardSummary(tenant).catch(() => null),
    ])
    if (seq !== loadSeq || tenant !== targetTenantId.value) return
    appInfo.value = info
    summary.value = cockpit
  } catch (error: any) {
    if (seq === loadSeq) loadError.value = error?.response?.data?.message || '获取后台概览失败。'
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`
}

const cacheHitRate = computed(() => {
  const ops = summary.value?.ops
  if (!ops) return '—'
  const total = ops.cacheHits + ops.cacheMisses
  return total > 0 ? `${((ops.cacheHits / total) * 100).toFixed(1)}%` : '—'
})

const abnormalLinks = computed(() => (summary.value?.brokenLinkCount ?? 0) + (summary.value?.intranetLinkCount ?? 0))

watch(targetTenantId, () => {
  appInfo.value = null
  summary.value = null
  void load()
}, { immediate: true })

const greeting = computed(() => {
  const hour = new Date().getHours()
  if (hour < 6) return '夜深了'
  if (hour < 12) return '早上好'
  if (hour < 14) return '中午好'
  if (hour < 18) return '下午好'
  return '晚上好'
})

const displayName = computed(() => authStore.user?.displayName || '管理员')
const tenantName = computed(() => appInfo.value?.tenantName || authStore.tenant?.name || '我的空间')

const numberFormat = new Intl.NumberFormat('zh-CN')
/** 概览数据未就绪或读取失败时的占位符，避免把未知值显示成 0。 */
const PLACEHOLDER = '—'
const formatCount = (value?: number | null) => (appInfo.value && typeof value === 'number' ? numberFormat.format(value) : PLACEHOLDER)

const spaceRoute = (slug: string) => (isPublicSpace.value ? `/admin/public-${slug}` : `/admin/${slug}`)

const kpis = computed<KpiCard[]>(() => [
  { label: isPublicSpace.value ? '当前空间' : '当前租户', value: isPublicSpace.value ? '公共导航空间' : (appInfo.value?.tenantName || PLACEHOLDER), hint: '站点设置', icon: Building2, to: spaceRoute('site'), tone: 'slate', numeric: false },
  { label: '分类数量', value: formatCount(appInfo.value?.categoryCount), hint: '管理分类', icon: FolderTree, to: spaceRoute('categories'), tone: 'accent', numeric: true },
  { label: '链接数量', value: formatCount(appInfo.value?.linkCount), hint: '管理链接', icon: Link2, to: spaceRoute('links'), tone: 'accent', numeric: true },
  { label: '应用版本', value: appInfo.value?.appVersion || PLACEHOLDER, hint: appInfo.value?.runtimeVersion ? `运行时 ${appInfo.value.runtimeVersion}` : '版本信息', icon: Sparkles, to: authStore.isSuperAdmin ? '/admin/updates' : '/admin/backup', tone: 'slate', numeric: true },
])

const quickActions = computed<QuickAction[]>(() => [
  { title: isPublicSpace.value ? '公共分类' : '分类管理', description: '创建一级 / 二级分类，拖拽或 AI 自动整理。', to: spaceRoute('categories'), icon: FolderTree },
  { title: isPublicSpace.value ? '公共链接' : '链接管理', description: '添加、编辑、巡检、AI 发现好站与深度整理。', to: spaceRoute('links'), icon: Link2 },
  { title: isPublicSpace.value ? '公共书签导入' : '书签导入', description: '从浏览器 HTML 书签文件批量导入。', to: spaceRoute('import'), icon: Upload },
  { title: isPublicSpace.value ? '公共主题外观' : '主题外观', description: '为 PC 与手机分别挑选前台主题。', to: spaceRoute('themes'), icon: Palette },
  { title: '书签分享', description: '生成临时分享链接，发给朋友查看。', to: '/admin/share', icon: Share2 },
  { title: '数据备份', description: '导出与恢复 JSON / HTML 备份及自动同步。', to: '/admin/backup', icon: HardDriveDownload },
])
</script>

<template>
  <div class="relative grid gap-6 lg:gap-8">
    <!-- Greeting -->
    <section class="flex flex-col gap-5 md:flex-row md:items-end md:justify-between">
      <div class="min-w-0">
        <div class="mb-2 flex flex-wrap items-center gap-2">
          <UiBadge variant="accent" dot>{{ isPublicSpace ? '公共导航空间' : tenantName }}</UiBadge>
          <UiBadge v-if="authStore.isSuperAdmin" variant="outline">超级管理员</UiBadge>
          <UiSpinner v-if="loading" label="正在同步" />
        </div>
        <h1 class="break-words text-2xl font-semibold tracking-[-0.02em] text-[var(--ui-text)] sm:text-[28px]">
          {{ isPublicSpace ? '公共导航工作台' : `${greeting}，${displayName}` }}
        </h1>
        <p class="mt-1.5 max-w-xl text-sm leading-relaxed text-[var(--ui-text-muted)]">
          {{ isPublicSpace ? '正在管理对所有访客公开展示的公共导航空间，左侧可随时切回「我的空间」。' : '在这里管理导航站的分类、链接、主题与系统设置。' }}
        </p>
      </div>
      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <RouterLink :to="isPublicSpace ? { path: '/', query: { view: 'public' } } : '/'" custom v-slot="{ navigate }">
          <UiButton variant="outline" size="md" class="h-10 sm:h-9" @click="navigate">
            <ExternalLink class="size-4" aria-hidden="true" />{{ isPublicSpace ? '预览公共前台' : '前往前台' }}
          </UiButton>
        </RouterLink>
        <RouterLink :to="spaceRoute('categories')" custom v-slot="{ navigate }">
          <UiButton variant="outline" size="md" class="h-10 sm:h-9" @click="navigate">
            <FolderTree class="size-4" aria-hidden="true" />分类管理
          </UiButton>
        </RouterLink>
        <RouterLink :to="spaceRoute('links')" custom v-slot="{ navigate }">
          <UiButton variant="primary" size="md" class="order-first col-span-2 h-10 sm:order-none sm:h-9" @click="navigate">
            <Link2 class="size-4" aria-hidden="true" />管理链接
          </UiButton>
        </RouterLink>
      </div>
    </section>

    <AdminLoadNotice :message="loadError" :loading="loading" @retry="load" />

    <!-- KPI cards -->
    <section aria-label="数据概览" class="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-4">
      <RouterLink
        v-for="kpi in kpis"
        :key="kpi.label"
        :to="kpi.to"
        class="group relative flex min-w-0 flex-col gap-4 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 shadow-[0_1px_2px_rgba(17,32,30,0.04)] transition-[border-color,box-shadow,transform] duration-200 hover:-translate-y-px hover:border-[var(--ui-border-strong)] hover:shadow-[0_8px_24px_-12px_rgba(17,32,30,0.18)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] sm:p-5"
      >
        <div class="flex items-center justify-between gap-3">
          <span class="text-[13px] font-medium text-[var(--ui-text-muted)]">{{ kpi.label }}</span>
          <span
            :class="[
              'grid size-8 shrink-0 place-items-center rounded-lg',
              kpi.tone === 'accent'
                ? 'bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]'
                : 'bg-[var(--ui-subtle)] text-[var(--ui-text-muted)]',
            ]"
          >
            <component :is="kpi.icon" class="size-4" :stroke-width="1.9" aria-hidden="true" />
          </span>
        </div>
        <div class="min-w-0">
          <div
            :class="[
              'truncate font-semibold tracking-[-0.02em] text-[var(--ui-text)]',
              kpi.numeric ? 'text-[26px] leading-8 tabular-nums sm:text-[28px]' : 'text-lg leading-8 sm:text-xl',
            ]"
            :title="kpi.value"
          >
            {{ kpi.value }}
          </div>
          <div class="mt-1 flex items-center gap-1 text-xs text-[var(--ui-text-subtle)] transition-colors group-hover:text-[var(--ui-accent)]">
            <span class="truncate">{{ kpi.hint }}</span>
            <ArrowRight class="size-3 shrink-0 -translate-x-0.5 opacity-0 transition-all duration-200 group-hover:translate-x-0 group-hover:opacity-100" aria-hidden="true" />
          </div>
        </div>
      </RouterLink>
    </section>

    <!-- Cockpit: Health, Security, Top Links & Ops -->
    <section v-if="summary" aria-label="运行驾驶舱" class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <!-- Health & Security -->
      <div class="grid gap-3 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 sm:p-5">
        <div class="flex items-center justify-between gap-2">
          <h2 class="inline-flex items-center gap-2 text-sm font-semibold text-[var(--ui-text)]">
            <Activity class="size-4 text-[var(--ui-accent)]" aria-hidden="true" />空间健康与安全
          </h2>
          <RouterLink :to="spaceRoute('links')" class="text-xs font-medium text-[var(--ui-accent)] hover:underline">去处理</RouterLink>
        </div>
        <div class="grid grid-cols-2 gap-2.5">
          <RouterLink :to="spaceRoute('links')" class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5 transition-colors hover:border-[var(--ui-border-strong)]">
            <div class="text-xs text-[var(--ui-text-subtle)]">异常 / 失效链接</div>
            <div class="mt-1 flex items-baseline gap-2">
              <span class="text-xl font-semibold tabular-nums" :class="(summary.brokenLinkCount ?? 0) > 0 ? 'text-[var(--ui-danger)]' : 'text-[var(--ui-text)]'">
                {{ abnormalLinks }}
              </span>
              <span class="text-[11px] text-[var(--ui-text-muted)]">失效 {{ summary.brokenLinkCount ?? 0 }} · 超时 {{ summary.intranetLinkCount ?? 0 }}</span>
            </div>
          </RouterLink>
          <RouterLink :to="spaceRoute('links')" class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5 transition-colors hover:border-[var(--ui-border-strong)]">
            <div class="inline-flex items-center gap-1 text-xs text-[var(--ui-text-subtle)]"><ImageOff class="size-3" aria-hidden="true" />待修复破图</div>
            <div class="mt-1 flex items-baseline gap-2">
              <span class="text-xl font-semibold tabular-nums" :class="(summary.brokenIconCount ?? 0) > 0 ? 'text-[var(--ui-warning)]' : 'text-[var(--ui-text)]'">
                {{ summary.brokenIconCount ?? 0 }}
              </span>
              <span v-if="summary.autoIconCount" class="text-[11px] text-[var(--ui-text-muted)]">自动图标 {{ summary.autoIconCount }}</span>
            </div>
          </RouterLink>
          <RouterLink :to="spaceRoute('submissions')" class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5 transition-colors hover:border-[var(--ui-border-strong)]">
            <div class="inline-flex items-center gap-1 text-xs text-[var(--ui-text-subtle)]"><Inbox class="size-3" aria-hidden="true" />待审投稿</div>
            <div class="mt-1 text-xl font-semibold tabular-nums" :class="(summary.pendingSubmissionCount ?? 0) > 0 ? 'text-[var(--ui-accent)]' : 'text-[var(--ui-text)]'">
              {{ summary.pendingSubmissionCount ?? 0 }}
            </div>
          </RouterLink>
          <RouterLink :to="spaceRoute('trash')" class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5 transition-colors hover:border-[var(--ui-border-strong)]">
            <div class="inline-flex items-center gap-1 text-xs text-[var(--ui-text-subtle)]"><Trash2 class="size-3" aria-hidden="true" />回收站</div>
            <div class="mt-1 text-xl font-semibold tabular-nums text-[var(--ui-text)]">
              {{ summary.trashCount ?? 0 }}
            </div>
          </RouterLink>
        </div>
        <div v-if="summary.security" class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] px-3 py-2.5 text-xs">
          <span class="inline-flex items-center gap-1.5 font-medium text-[var(--ui-text)]">
            <ShieldCheck class="size-3.5 text-[var(--ui-accent)]" aria-hidden="true" />账户安全
          </span>
          <div class="flex flex-wrap items-center gap-1.5">
            <UiBadge :variant="summary.security.twoFactorEnabled ? 'success' : 'warning'" dot>2FA {{ summary.security.twoFactorEnabled ? '已开启' : '未开启' }}</UiBadge>
            <UiBadge :variant="summary.security.passkeyCount > 0 ? 'success' : 'outline'">Passkey {{ summary.security.passkeyCount }}</UiBadge>
            <UiBadge variant="outline">活跃设备 {{ summary.security.activeSessionCount }}</UiBadge>
            <RouterLink to="/admin/security" class="ml-1 font-medium text-[var(--ui-accent)] hover:underline">管理</RouterLink>
          </div>
        </div>
        <div v-if="summary.backup" class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] px-3 py-2.5 text-xs">
          <span class="inline-flex items-center gap-1.5 font-medium text-[var(--ui-text)]">
            <CloudUpload class="size-3.5 text-[var(--ui-accent)]" aria-hidden="true" />自动备份
          </span>
          <div class="flex items-center gap-2">
            <UiBadge :variant="summary.backup.lastError ? 'danger' : summary.backup.enabled ? 'success' : 'outline'" dot>
              {{ summary.backup.lastError ? '最近失败' : summary.backup.enabled ? '已启用' : '未启用' }}
            </UiBadge>
            <RouterLink to="/admin/backup" class="font-medium text-[var(--ui-accent)] hover:underline">查看</RouterLink>
          </div>
        </div>
      </div>

      <!-- Top Frequent Links -->
      <div class="grid content-start gap-3 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 sm:p-5">
        <div class="flex items-center justify-between gap-2">
          <h2 class="inline-flex items-center gap-2 text-sm font-semibold text-[var(--ui-text)]">
            <Flame class="size-4 text-[var(--ui-warning)]" aria-hidden="true" />最常访问书签
          </h2>
          <span class="text-xs text-[var(--ui-text-subtle)]">Top {{ summary.topLinks?.length ?? 0 }}</span>
        </div>
        <ul v-if="summary.topLinks?.length" class="divide-y divide-[var(--ui-border)]">
          <li v-for="link in summary.topLinks.slice(0, 6)" :key="link.id" class="flex items-center justify-between gap-3 py-2 text-[13px]">
            <a :href="link.url" target="_blank" rel="noopener noreferrer" class="min-w-0 flex-1 truncate font-medium text-[var(--ui-text)] hover:text-[var(--ui-accent)]">
              {{ link.title }}
            </a>
            <UiBadge variant="outline" class="hidden shrink-0 sm:inline-flex">{{ link.categoryName || '未分类' }}</UiBadge>
            <span class="shrink-0 font-mono text-xs tabular-nums text-[var(--ui-text-muted)]">{{ link.clickCount }} 次</span>
          </li>
        </ul>
        <p v-else class="text-xs text-[var(--ui-text-subtle)]">暂无点击记录，前往门户访问书签后将在此展示热度榜。</p>

        <div v-if="summary.ops" class="mt-1 grid grid-cols-3 gap-2 border-t border-[var(--ui-border)] pt-3 text-xs">
          <div>
            <span class="inline-flex items-center gap-1 text-[var(--ui-text-subtle)]"><Server class="size-3" aria-hidden="true" />缓存命中</span>
            <p class="mt-0.5 font-semibold tabular-nums text-[var(--ui-text)]">{{ cacheHitRate }}</p>
          </div>
          <div>
            <span class="text-[var(--ui-text-subtle)]">图标磁盘缓存</span>
            <p class="mt-0.5 font-semibold tabular-nums text-[var(--ui-text)]">{{ formatBytes(summary.ops.iconCacheBytes) }} ({{ summary.ops.iconCacheFiles }})</p>
          </div>
          <div>
            <span class="text-[var(--ui-text-subtle)]">DB 连接 / 等待</span>
            <p class="mt-0.5 font-semibold tabular-nums text-[var(--ui-text)]">{{ summary.ops.dbOpenConns }} / {{ summary.ops.dbWaitCount }}</p>
          </div>
        </div>
      </div>
    </section>

    <!-- Quick actions -->
    <section aria-labelledby="quick-actions-title" class="grid gap-4">
      <div class="flex items-end justify-between gap-3">
        <div>
          <h2 id="quick-actions-title" class="text-base font-semibold text-[var(--ui-text)]">快捷操作</h2>
          <p class="mt-0.5 text-[13px] text-[var(--ui-text-subtle)]">常用管理入口，一步直达。</p>
        </div>
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 sm:gap-4 xl:grid-cols-3">
        <RouterLink
          v-for="action in quickActions"
          :key="action.to + action.title"
          :to="action.to"
          class="group flex min-w-0 items-start gap-3 rounded-2xl sm:gap-4 border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 transition-[border-color,box-shadow,background-color] duration-200 hover:border-[color-mix(in_srgb,var(--ui-accent)_35%,var(--ui-border))] hover:shadow-[0_8px_24px_-14px_rgba(15,118,110,0.35)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] sm:p-5"
        >
          <span class="grid size-10 shrink-0 place-items-center rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] text-[var(--ui-text-muted)] transition-colors duration-200 group-hover:border-transparent group-hover:bg-[var(--ui-accent-soft)] group-hover:text-[var(--ui-accent)]">
            <component :is="action.icon" class="size-[18px]" :stroke-width="1.85" aria-hidden="true" />
          </span>
          <span class="min-w-0 flex-1">
            <span class="flex items-center gap-1.5 text-sm font-semibold text-[var(--ui-text)]">
              <span class="truncate">{{ action.title }}</span>
              <ArrowUpRight class="size-3.5 shrink-0 text-[var(--ui-text-subtle)] opacity-0 transition-all duration-200 group-hover:translate-x-0.5 group-hover:-translate-y-0.5 group-hover:text-[var(--ui-accent)] group-hover:opacity-100" aria-hidden="true" />
            </span>
            <span class="mt-1 line-clamp-2 text-[13px] text-[var(--ui-text-subtle)] sm:block sm:truncate">{{ action.description }}</span>
          </span>
        </RouterLink>
      </div>
    </section>
  </div>
</template>
