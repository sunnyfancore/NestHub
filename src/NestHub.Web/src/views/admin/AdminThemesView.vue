<script setup lang="ts">
import AdminLoadNotice from '@/components/admin/AdminLoadNotice.vue'
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Check, Eye, Monitor, Moon, Save, Smartphone, Sun, Undo2 } from 'lucide-vue-next'
import { getAdminThemes } from '@/api/admin'
import { getSiteSettings, updateSiteSettings } from '@/api/site'
import { UiBadge, UiButton, UiSelect, UiSpinner } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { cn } from '@/lib/utils'
import type { AdminThemeOption, SaveSiteSettingsRequest } from '@/types/models'
import { themes as themeDefs, resolveTheme, type NavLayout } from '@/themes'
import { writeThemeSnapshot } from '@/themes/boot'

type ThemeCard = AdminThemeOption & { nav: NavLayout; scheme: 'both' | 'dark-only' }

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)
let loadSeq = 0

const ready = ref(false)
const loadError = ref('')
const loading = ref(false)
const saving = ref(false)
const CACHE_KEY = 'nesthub-portal-cache'
const themes = ref<ThemeCard[]>([])
const previewScheme = ref<'light' | 'dark'>('light')
const navLabels: Record<NavLayout, string> = { classic: '经典原版', topbar: '现代顶栏', dock: '桌面起始页', workspace: '无框工作台' }
const form = ref<SaveSiteSettingsRequest>({
  title: '',
  subtitle: '',
  description: '',
  logoText: '',
  searchPlaceholder: '',
  footerText: '',
  themeName: 'default2',
  mobileThemeName: 'default2',
})
/** 最近一次从服务端读取或保存成功的主题，用于判断是否有未保存修改。 */
const saved = ref({ pc: '', mobile: '' })

const themeOptions = computed(() => themes.value.map(theme => ({ label: theme.title, value: theme.name })))
const dirty = computed(() => ready.value && (form.value.themeName !== saved.value.pc || form.value.mobileThemeName !== saved.value.mobile))

function previewTheme(name: string) {
  const view = targetTenantId.value ? 'public' : 'personal'
  window.open(`/?preview=${encodeURIComponent(name)}&view=${view}`, '_blank', 'noopener,noreferrer')
}

/** 仅深色主题始终以深色预览，其余主题跟随预览模式切换。 */
function isPreviewDark(theme: ThemeCard) {
  return theme.scheme === 'dark-only' || previewScheme.value === 'dark'
}

function rememberSaved() {
  saved.value = { pc: form.value.themeName || '', mobile: form.value.mobileThemeName || '' }
}

/** 选择主题；保存进行中时忽略，避免慢响应回写覆盖用户的新选择。 */
function selectTheme(target: 'pc' | 'mobile', name: string) {
  if (saving.value) return
  if (target === 'pc') form.value.themeName = name
  else form.value.mobileThemeName = name
}

function discardChanges() {
  if (saving.value) return
  form.value.themeName = saved.value.pc
  form.value.mobileThemeName = saved.value.mobile
}

async function load() {
  const seq = ++loadSeq
  const tenant = targetTenantId.value
  loading.value = true
  loadError.value = ''

  try {
    const [available, site] = await Promise.all([getAdminThemes(), getSiteSettings(tenant)])
    if (seq !== loadSeq || tenant !== targetTenantId.value) return
    themes.value = themeDefs
      .map(def => ({ ...available.find(theme => theme.name === def.name)!, name: def.name, title: def.title, nav: def.nav, scheme: def.scheme }))
      .filter(theme => theme.version)
    form.value = site
    form.value.themeName = resolveTheme(form.value.themeName)
    form.value.mobileThemeName = resolveTheme(form.value.mobileThemeName)
    rememberSaved()
    ready.value = true
  } catch (error: any) {
    if (seq === loadSeq) loadError.value = error?.response?.data?.message || '获取主题信息失败。'
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function submit() {
  if (!ready.value || loading.value || saving.value) return
  const tenant = targetTenantId.value
  saving.value = true

  try {
    const updated = await updateSiteSettings({ ...form.value }, tenant)
    if (tenant !== targetTenantId.value) return
    form.value = updated
    localStorage.removeItem(CACHE_KEY)
    if (!tenant) {
      writeThemeSnapshot(form.value.themeName, form.value.mobileThemeName)
    }
    rememberSaved()
    toast.success(tenant ? '公共空间主题设置已保存。' : '主题设置已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '主题设置保存失败。')
  } finally {
    saving.value = false
  }
}

watch(targetTenantId, () => {
  ready.value = false
  saving.value = false
  void load()
}, { immediate: true })

const segmentClass = (active: boolean) => cn(
  'inline-flex h-10 cursor-pointer items-center justify-center gap-1.5 rounded-md px-3 sm:h-7 text-[13px] font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]',
  active
    ? 'bg-[var(--ui-bg)] text-[var(--ui-text)] shadow-[0_1px_2px_rgba(17,32,30,0.08),0_0_0_1px_var(--ui-border)]'
    : 'text-[var(--ui-text-subtle)] hover:text-[var(--ui-text)]',
)
</script>

<template>
    <div class="relative grid gap-5">
      <header class="flex flex-wrap items-end justify-between gap-3">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h1 class="text-xl font-semibold tracking-tight text-[var(--ui-text)] sm:text-2xl">{{ targetTenantId ? '公共主题外观' : '主题外观' }}</h1>
            <UiBadge v-if="targetTenantId" variant="accent">公共空间</UiBadge>
          </div>
          <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">
            {{ targetTenantId ? '为公共导航视图单独指定 PC 与手机前台主题，不影响你的个人空间主题。' : '分别为 PC 与手机端挑选前台导航主题。' }}
          </p>
        </div>
      </header>
      <AdminLoadNotice :message="loadError" :loading="loading" @retry="load" />

    <div v-if="loading && !ready" class="flex min-h-60 items-center justify-center rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)]">
      <UiSpinner label="正在加载主题…" />
    </div>

    <template v-if="ready">
      <!-- Configuration bar -->
      <section
        aria-label="主题配置"
        class="z-20 lg:sticky lg:top-[76px] flex flex-col gap-4 rounded-2xl border border-[var(--ui-border)] bg-[color-mix(in_srgb,var(--ui-surface)_92%,transparent)] p-4 shadow-[0_1px_2px_rgba(17,32,30,0.04),0_12px_32px_-24px_rgba(17,32,30,0.35)] backdrop-blur-md sm:p-5 lg:flex-row lg:items-end"
      >
        <div class="grid min-w-0 flex-1 gap-4 sm:grid-cols-2">
          <label class="grid min-w-0 gap-1.5">
            <span class="flex items-center gap-1.5 text-xs font-medium text-[var(--ui-text-muted)]">
              <Monitor class="size-3.5" aria-hidden="true" />PC 主题
            </span>
            <UiSelect v-model="form.themeName" :options="themeOptions" :disabled="saving" aria-label="PC 主题" placeholder="选择 PC 主题" class="[&_[role=combobox]]:h-10 sm:[&_[role=combobox]]:h-9" />
          </label>
          <label class="grid min-w-0 gap-1.5">
            <span class="flex items-center gap-1.5 text-xs font-medium text-[var(--ui-text-muted)]">
              <Smartphone class="size-3.5" aria-hidden="true" />手机主题
            </span>
            <UiSelect v-model="form.mobileThemeName" :options="themeOptions" :disabled="saving" aria-label="手机主题" placeholder="选择手机主题" class="[&_[role=combobox]]:h-10 sm:[&_[role=combobox]]:h-9" />
          </label>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3 lg:justify-end">
          <UiBadge v-if="dirty" variant="warning" dot>有未保存的更改</UiBadge>
          <UiBadge v-else variant="success">
            <Check class="size-3" aria-hidden="true" />已同步
          </UiBadge>
          <UiButton variant="primary" class="h-10 sm:h-9" :loading="saving" @click="submit">
            <Save v-if="!saving" class="size-4" aria-hidden="true" />保存设置
          </UiButton>
        </div>
      </section>

      <!-- Gallery header -->
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0">
          <h2 class="text-base font-semibold text-[var(--ui-text)]">主题库</h2>
          <p class="mt-0.5 text-[13px] text-[var(--ui-text-subtle)]">共 {{ themes.length }} 款主题，缩略图实时使用主题配色渲染，点击可在新窗口预览。</p>
        </div>
        <div class="grid shrink-0 grid-cols-2 items-center gap-0.5 rounded-lg bg-[var(--ui-subtle)] p-0.5 ring-1 ring-inset ring-[var(--ui-border)] sm:inline-flex" role="group" aria-label="预览配色">
          <button type="button" :class="segmentClass(previewScheme === 'light')" :aria-pressed="previewScheme === 'light'" @click="previewScheme = 'light'">
            <Sun class="size-3.5" aria-hidden="true" />浅色
          </button>
          <button type="button" :class="segmentClass(previewScheme === 'dark')" :aria-pressed="previewScheme === 'dark'" @click="previewScheme = 'dark'">
            <Moon class="size-3.5" aria-hidden="true" />深色
          </button>
        </div>
      </div>

      <!-- Theme gallery -->
      <div class="grid grid-cols-[repeat(auto-fill,minmax(min(320px,100%),1fr))] gap-4">
        <article
          v-for="theme in themes"
          :key="theme.name"
          :class="cn(
            'group/card flex min-w-0 flex-col overflow-hidden rounded-2xl border bg-[var(--ui-surface)] transition-[border-color,box-shadow] duration-200',
            form.themeName === theme.name || form.mobileThemeName === theme.name
              ? 'border-[var(--ui-accent)] shadow-[0_0_0_3px_var(--ui-ring)]'
              : 'border-[var(--ui-border)] hover:border-[var(--ui-border-strong)] hover:shadow-[0_10px_28px_-18px_rgba(17,32,30,0.3)]',
          )"
        >
          <div class="p-2 pb-0">
            <button
              type="button"
              class="theme-card__thumb relative block aspect-[16/10] w-full cursor-pointer overflow-hidden rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-0 transition-transform duration-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] focus-visible:ring-offset-2"
              :aria-label="`在新窗口预览 ${theme.title}`"
              @click="previewTheme(theme.name)"
            >
              <span
                class="theme-preview"
                :class="{ 'is-dark': isPreviewDark(theme) }"
                :data-portal-theme="theme.name"
                :data-portal-nav="theme.nav"
                aria-hidden="true"
              >
                <span v-if="theme.nav === 'workspace' || theme.nav === 'classic'" class="theme-preview__sidebar">
                  <span class="theme-preview__brand"><i></i><b></b></span>
                  <span class="theme-preview__nav-list">
                    <template v-for="item in 5" :key="item">
                      <span class="theme-preview__nav" :class="{ 'is-active': item === 1 }"><i></i><b></b></span>
                    </template>
                  </span>
                </span>
                <span class="theme-preview__main">
                  <span v-if="theme.nav === 'topbar'" class="theme-preview__topbar">
                    <span class="theme-preview__brand"><i></i><b></b></span>
                    <span class="theme-preview__pills">
                      <span class="theme-preview__pill is-active"></span>
                      <span class="theme-preview__pill"></span>
                      <span class="theme-preview__pill"></span>
                      <span class="theme-preview__pill"></span>
                    </span>
                    <span class="theme-preview__dot"></span>
                  </span>
                  <span v-if="theme.nav === 'dock'" class="theme-preview__clock">
                    <i></i><b></b>
                  </span>
                  <span class="theme-preview__top">
                    <span class="theme-preview__search"><i></i></span>
                    <span v-if="theme.nav === 'workspace'" class="theme-preview__switch">
                      <i class="is-active"></i><i></i><i></i>
                    </span>
                  </span>
                  <span class="theme-preview__content">
                    <span v-for="section in (theme.nav === 'dock' ? 1 : 2)" :key="section" class="theme-preview__section">
                      <span class="theme-preview__heading"></span>
                      <span class="theme-preview__grid">
                        <span v-for="item in (theme.nav === 'dock' ? 12 : section === 1 ? 8 : 4)" :key="item" class="theme-preview__link"><i></i><b></b></span>
                      </span>
                    </span>
                  </span>
                  <span v-if="theme.nav === 'dock'" class="theme-preview__dock">
                    <span class="theme-preview__dock-item is-active"></span>
                    <span class="theme-preview__dock-item"></span>
                    <span class="theme-preview__dock-item"></span>
                    <span class="theme-preview__dock-item"></span>
                  </span>
                </span>
              </span>
              <span class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition-all duration-200 group-hover/card:bg-black/[0.18] group-hover/card:opacity-100" aria-hidden="true">
                <span class="inline-flex items-center gap-1.5 rounded-full bg-white/95 px-3 py-1.5 text-xs font-medium text-[#11201e] shadow-lg">
                  <Eye class="size-3.5" />新窗口预览
                </span>
              </span>
            </button>
          </div>

          <div class="flex flex-1 flex-col gap-3 p-4">
            <div class="flex items-start justify-between gap-3">
              <h3 class="min-w-0 truncate text-[15px] font-semibold text-[var(--ui-text)]">{{ theme.title }}</h3>
              <span class="shrink-0 pt-0.5 font-mono text-[11px] text-[var(--ui-text-subtle)]">v{{ theme.version }}</span>
            </div>
            <div class="flex flex-wrap gap-1.5">
              <UiBadge variant="outline" class="rounded-md px-2 text-[11px]">{{ navLabels[theme.nav] }}</UiBadge>
              <UiBadge v-if="theme.scheme === 'dark-only'" class="rounded-md bg-[#1f2329] px-2 text-[11px] text-[#eef1f5]">
                <Moon class="size-3" aria-hidden="true" />仅深色
              </UiBadge>
              <UiBadge v-if="form.themeName === theme.name" variant="accent" class="rounded-md px-2 text-[11px]">
                <Monitor class="size-3" aria-hidden="true" />当前 PC
              </UiBadge>
              <UiBadge v-if="form.mobileThemeName === theme.name" variant="accent" class="rounded-md px-2 text-[11px]">
                <Smartphone class="size-3" aria-hidden="true" />当前手机
              </UiBadge>
            </div>
            <p class="line-clamp-2 text-[13px] leading-relaxed text-[var(--ui-text-muted)]">{{ theme.description }}</p>
            <div class="mt-auto grid grid-cols-3 gap-2 border-t border-[var(--ui-border)] pt-3 sm:flex sm:flex-wrap">
              <UiButton size="xs" variant="ghost" class="h-10 sm:h-7" @click="previewTheme(theme.name)">
                <Eye class="size-3.5" aria-hidden="true" />预览
              </UiButton>
              <div class="contents sm:ml-auto sm:flex sm:flex-wrap sm:gap-2">
                <UiButton
                  size="xs"
                  class="h-10 sm:h-7"
                  :variant="form.themeName === theme.name ? 'secondary' : 'outline'"
                  :disabled="saving || form.themeName === theme.name"
                  @click="selectTheme('pc', theme.name)"
                >
                  <Check v-if="form.themeName === theme.name" class="size-3.5" aria-hidden="true" />
                  <Monitor v-else class="size-3.5" aria-hidden="true" />设为 PC
                </UiButton>
                <UiButton
                  size="xs"
                  class="h-10 sm:h-7"
                  :variant="form.mobileThemeName === theme.name ? 'secondary' : 'outline'"
                  :disabled="saving || form.mobileThemeName === theme.name"
                  @click="selectTheme('mobile', theme.name)"
                >
                  <Check v-if="form.mobileThemeName === theme.name" class="size-3.5" aria-hidden="true" />
                  <Smartphone v-else class="size-3.5" aria-hidden="true" />设为手机
                </UiButton>
              </div>
            </div>
          </div>
        </article>
      </div>

      <!-- 移动端保存栏：有未保存更改时吸附在底部导航上方，无需滚回顶部即可保存。 -->
      <div
        v-if="dirty"
        class="sticky bottom-[calc(4.5rem+env(safe-area-inset-bottom,0px))] z-20 flex items-center gap-2 rounded-2xl border border-[var(--ui-border)] bg-[color-mix(in_srgb,var(--ui-surface)_90%,transparent)] px-4 py-3 shadow-[0_12px_32px_-16px_rgba(17,32,30,0.35)] backdrop-blur-md lg:hidden"
      >
        <UiBadge variant="warning" dot class="mr-auto">有未保存的更改</UiBadge>
        <UiButton variant="ghost" class="h-10" :disabled="saving" @click="discardChanges">
          <Undo2 class="size-4" aria-hidden="true" />放弃
        </UiButton>
        <UiButton variant="primary" class="h-10" :loading="saving" @click="submit">
          <Save v-if="!saving" class="size-4" aria-hidden="true" />保存设置
        </UiButton>
      </div>
    </template>
  </div>
</template>

<style scoped>
.theme-card__thumb:hover .theme-preview {
  transform: scale(1.015);
}

/* ── Live preview: every colour/shape comes from the theme's --nh-* tokens ── */
.theme-preview {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  width: 100%;
  height: 100%;
  overflow: hidden;
  background-color: var(--nh-bg);
  background-image: var(--nh-bg-image);
  background-size: var(--nh-bg-size, auto);
  background-repeat: var(--nh-bg-repeat, no-repeat);
  color: var(--nh-text);
  text-align: left;
  transition: transform 0.3s ease;
}

.theme-preview[data-portal-nav="workspace"],
.theme-preview[data-portal-nav="classic"] {
  grid-template-columns: 24% minmax(0, 1fr);
}

.theme-preview[data-portal-theme="default2"] .theme-preview__sidebar {
  margin: 5px 0 5px 5px;
  border: 1px solid var(--nh-border);
  border-radius: 7px;
  box-shadow: var(--nh-shadow-2);
}

.theme-preview[data-portal-nav="classic"] .theme-preview__section {
  padding: 5px 6px 6px;
  border: 1px solid var(--nh-border);
  border-radius: calc(var(--nh-radius-section) / 2.6);
  background: var(--nh-surface);
  box-shadow: var(--nh-shadow-1);
}

.theme-preview[data-portal-nav="classic"] .theme-preview__heading {
  width: 28%;
  border-left: 2px solid var(--nh-accent);
  box-shadow: 0 4px 0 -3px var(--nh-border);
}

.theme-preview i,
.theme-preview b {
  display: block;
  flex-shrink: 0;
}

.theme-preview__sidebar {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  padding: 9px 7px;
  border-right: 1px solid color-mix(in srgb, var(--nh-sidebar-border) 90%, transparent);
  background: var(--nh-sidebar-bg);
}

.theme-preview__brand {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.theme-preview__brand i {
  width: 13px;
  height: 13px;
  border-radius: 4px;
  background: var(--nh-accent);
}

.theme-preview__brand b {
  width: 26px;
  height: 5px;
  border-radius: 3px;
  background: color-mix(in srgb, var(--nh-text) 70%, transparent);
}

.theme-preview__sidebar .theme-preview__brand b {
  width: 58%;
  background: color-mix(in srgb, var(--nh-sidebar-text) 70%, transparent);
}

.theme-preview__nav-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.theme-preview__nav {
  display: flex;
  align-items: center;
  gap: 4px;
  height: 14px;
  padding: 0 5px;
  border-radius: 4px;
}

.theme-preview__nav i {
  width: 6px;
  height: 6px;
  border-radius: 2px;
  background: color-mix(in srgb, var(--nh-sidebar-text) 55%, transparent);
}

.theme-preview__nav b {
  width: 62%;
  height: 4px;
  border-radius: 2px;
  background: color-mix(in srgb, var(--nh-sidebar-text) 38%, transparent);
}

.theme-preview__nav.is-active {
  background: var(--nh-sidebar-active-bg);
}

.theme-preview__nav.is-active :is(i, b) {
  background: var(--nh-sidebar-active-text);
}

.theme-preview__main {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 7px;
  min-width: 0;
  padding: 8px 10px;
}

/* ── Archetype 1: Topbar ── */
.theme-preview[data-portal-nav="topbar"] .theme-preview__main {
  padding: 0 10px 8px;
}

.theme-preview__topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  margin: 0 -10px;
  padding: 5px 10px;
  border-bottom: 1px solid color-mix(in srgb, var(--nh-border) 75%, transparent);
  background: color-mix(in srgb, var(--nh-surface-raised) 74%, transparent);
}

.theme-preview__pills {
  display: flex;
  align-items: center;
  gap: 3px;
  padding: 2px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--nh-text) 7%, transparent);
}

.theme-preview__pill {
  width: 18px;
  height: 8px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--nh-text) 16%, transparent);
}

.theme-preview__pill.is-active {
  width: 22px;
  background: var(--nh-surface-raised);
  box-shadow: 0 1px 2px rgb(0 0 0 / 0.12);
}

.theme-preview__dot {
  width: 12px;
  height: 12px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--nh-accent) 22%, var(--nh-surface));
}

/* ── Archetype 2: Dock start page ── */
.theme-preview[data-portal-nav="dock"] .theme-preview__main {
  align-items: center;
  justify-content: flex-start;
  gap: 6px;
  padding: 12px 14px 26px;
}

.theme-preview__clock {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
  margin-bottom: 1px;
}

.theme-preview__clock i {
  width: 44px;
  height: 12px;
  border-radius: 4px;
  background: var(--nh-text);
  opacity: 0.88;
}

.theme-preview__clock b {
  width: 62px;
  height: 4px;
  border-radius: 2px;
  background: var(--nh-text-muted);
  opacity: 0.55;
}

.theme-preview__dock {
  position: absolute;
  left: 50%;
  bottom: 7px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 3px 5px;
  border: 1px solid color-mix(in srgb, var(--nh-text) 14%, transparent);
  border-radius: 999px;
  background: color-mix(in srgb, var(--nh-surface-raised) 76%, transparent);
  box-shadow: 0 6px 14px -6px rgb(0 0 0 / 0.35);
  transform: translateX(-50%);
}

.theme-preview__dock-item {
  width: 18px;
  height: 9px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--nh-text) 20%, transparent);
}

.theme-preview__dock-item.is-active {
  width: 24px;
  background: var(--nh-accent);
}

/* ── Search bar + workspace view switch ── */
.theme-preview__top {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  width: 100%;
  padding: 2px 0 0;
}

.theme-preview[data-portal-nav="workspace"] .theme-preview__top {
  justify-content: space-between;
}

.theme-preview__search {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  width: 68%;
  height: 16px;
  padding: 0 2px;
  border: 1px solid var(--nh-border);
  border-radius: 999px;
  background: var(--nh-surface-raised);
  box-shadow: var(--nh-shadow-2);
}

.theme-preview[data-portal-nav="workspace"] .theme-preview__search {
  flex: 1;
  width: auto;
  height: 15px;
  border-radius: 5px;
}

.theme-preview__search i {
  width: 16px;
  height: 10px;
  border-radius: 999px;
  background: var(--nh-accent);
}

.theme-preview[data-portal-nav="workspace"] .theme-preview__search i {
  border-radius: 3px;
}

.theme-preview__switch {
  display: flex;
  align-items: center;
  gap: 2px;
  height: 15px;
  padding: 2px;
  border: 1px solid var(--nh-border);
  border-radius: 5px;
  background: var(--nh-surface-sunken);
}

.theme-preview__switch i {
  width: 10px;
  height: 9px;
  border-radius: 3px;
  background: transparent;
}

.theme-preview__switch i.is-active {
  background: var(--nh-surface-raised);
  box-shadow: 0 1px 2px rgb(0 0 0 / 0.12);
}

.theme-preview__content {
  display: flex;
  flex-direction: column;
  gap: 7px;
  width: 100%;
  min-width: 0;
}

.theme-preview__section {
  display: block;
}

.theme-preview__heading {
  display: block;
  width: 24%;
  height: 4px;
  margin-bottom: 5px;
  border-radius: 2px;
  background: color-mix(in srgb, var(--nh-text) 72%, transparent);
}

.theme-preview[data-portal-nav="workspace"] .theme-preview__heading {
  box-shadow: 0 4px 0 -3px var(--nh-border);
}

.theme-preview[data-portal-nav="dock"] .theme-preview__heading {
  width: 18%;
  margin: 0 auto 6px;
  opacity: 0.6;
}

.theme-preview__grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 5px;
}

.theme-preview[data-portal-nav="dock"] .theme-preview__grid {
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 7px 6px;
}

.theme-preview__link {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  height: 16px;
  padding: 0 4px;
  border: 1px solid color-mix(in srgb, var(--nh-border) 82%, transparent);
  border-radius: calc(var(--nh-radius-card) / 2.2);
  background: var(--nh-card);
  box-shadow: 0 2px 6px -4px rgb(0 0 0 / 0.14);
}

.theme-preview__link i {
  width: 8px;
  height: 8px;
  border-radius: 3px;
  background: var(--nh-accent);
}

.theme-preview__link b {
  flex: 1;
  height: 3px;
  border-radius: 2px;
  background: var(--nh-text-muted);
  opacity: 0.6;
}

.theme-preview[data-portal-nav="dock"] .theme-preview__link {
  flex-direction: column;
  justify-content: center;
  gap: 3px;
  height: auto;
  padding: 0;
  border-color: transparent;
  background: transparent;
  box-shadow: none;
}

.theme-preview[data-portal-nav="dock"] .theme-preview__link i {
  width: 15px;
  height: 15px;
  border-radius: 5px;
  background: var(--nh-surface-raised);
  box-shadow: 0 3px 8px -3px rgb(0 0 0 / 0.35), inset 0 0 0 1px color-mix(in srgb, var(--nh-accent) 32%, transparent);
}

.theme-preview[data-portal-nav="dock"] .theme-preview__link b {
  flex: none;
  width: 72%;
  height: 2.5px;
}

@media (prefers-reduced-motion: reduce) {
  .theme-preview {
    transition: none;
  }

  .theme-card__thumb:hover .theme-preview {
    transform: none;
  }
}
</style>
