<script setup lang="ts">
import { computed, onMounted, ref, type Component } from 'vue'
import {
  ArrowRight,
  ArrowUpRight,
  Building2,
  ExternalLink,
  FolderTree,
  HardDriveDownload,
  Link2,
  Palette,
  Share2,
  Sparkles,
  Upload,
} from 'lucide-vue-next'
import { getAppInfo, type AppInfo } from '@/api/app'
import AdminLoadNotice from '@/components/admin/AdminLoadNotice.vue'
import { UiBadge, UiButton, UiSpinner } from '@/components/ui'
import { useAuthStore } from '@/stores/auth'

interface KpiCard { label: string; value: string; hint: string; icon: Component; to: string; tone: 'accent' | 'slate'; numeric: boolean }
interface QuickAction { title: string; description: string; to: string; icon: Component }

const authStore = useAuthStore()
const loading = ref(false)
const appInfo = ref<AppInfo | null>(null)
const loadError = ref('')

async function load() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''

  try {
    appInfo.value = await getAppInfo()
  } catch (error: any) {
    loadError.value = error?.response?.data?.message || '获取后台概览失败。'
  } finally {
    loading.value = false
  }
}

onMounted(load)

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

const kpis = computed<KpiCard[]>(() => [
  { label: '当前租户', value: appInfo.value?.tenantName || PLACEHOLDER, hint: '站点设置', icon: Building2, to: '/admin/site', tone: 'slate', numeric: false },
  { label: '分类数量', value: formatCount(appInfo.value?.categoryCount), hint: '管理分类', icon: FolderTree, to: '/admin/categories', tone: 'accent', numeric: true },
  { label: '链接数量', value: formatCount(appInfo.value?.linkCount), hint: '管理链接', icon: Link2, to: '/admin/links', tone: 'accent', numeric: true },
  { label: '应用版本', value: appInfo.value?.appVersion || PLACEHOLDER, hint: appInfo.value?.runtimeVersion ? `运行时 ${appInfo.value.runtimeVersion}` : '版本信息', icon: Sparkles, to: authStore.isSuperAdmin ? '/admin/updates' : '/admin/backup', tone: 'slate', numeric: true },
])

const quickActions: QuickAction[] = [
  { title: '分类管理', description: '创建一级 / 二级分类，拖拽调整排序。', to: '/admin/categories', icon: FolderTree },
  { title: '我的链接', description: '添加、编辑和批量整理导航书签。', to: '/admin/links', icon: Link2 },
  { title: '书签导入', description: '从浏览器 HTML 书签文件批量导入。', to: '/admin/import', icon: Upload },
  { title: '主题外观', description: '为 PC 与手机分别挑选前台主题。', to: '/admin/themes', icon: Palette },
  { title: '书签分享', description: '生成临时分享链接，发给朋友查看。', to: '/admin/share', icon: Share2 },
  { title: '数据备份 & 扩展 API', description: '导出 JSON / HTML 备份，获取接口密钥。', to: '/admin/backup', icon: HardDriveDownload },
]
</script>

<template>
  <div class="relative grid gap-6 lg:gap-8">
    <!-- Greeting -->
    <section class="flex flex-col gap-5 md:flex-row md:items-end md:justify-between">
      <div class="min-w-0">
        <div class="mb-2 flex flex-wrap items-center gap-2">
          <UiBadge variant="accent" dot>{{ tenantName }}</UiBadge>
          <UiBadge v-if="authStore.isSuperAdmin" variant="outline">超级管理员</UiBadge>
          <UiSpinner v-if="loading" label="正在同步" />
        </div>
        <h1 class="break-words text-2xl font-semibold tracking-[-0.02em] text-[var(--ui-text)] sm:text-[28px]">
          {{ greeting }}，{{ displayName }}
        </h1>
        <p class="mt-1.5 max-w-xl text-sm leading-relaxed text-[var(--ui-text-muted)]">
          在这里管理导航站的分类、链接、主题与系统设置。
        </p>
      </div>
      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <RouterLink to="/" custom v-slot="{ navigate }">
          <UiButton variant="outline" size="md" class="h-10 sm:h-9" @click="navigate">
            <ExternalLink class="size-4" aria-hidden="true" />前往前台
          </UiButton>
        </RouterLink>
        <RouterLink to="/admin/categories" custom v-slot="{ navigate }">
          <UiButton variant="outline" size="md" class="h-10 sm:h-9" @click="navigate">
            <FolderTree class="size-4" aria-hidden="true" />分类管理
          </UiButton>
        </RouterLink>
        <RouterLink to="/admin/links" custom v-slot="{ navigate }">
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
