<script setup lang="ts">
import AdminLoadNotice from '@/components/admin/AdminLoadNotice.vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Check, Globe, Image, ImageUp, LayoutPanelTop, Plus, Save, Search, Trash2, Type, Undo2, Wand2, Wifi } from 'lucide-vue-next'
import { getAiConfig, testAiConfig, updateAiConfig } from '@/api/admin'
import { getSiteSettings, updateCustomSearchEngines, updateSiteSettings, uploadLogo, uploadWallpaper } from '@/api/site'
import { UiBadge, UiButton, UiInput, UiSpinner, UiSwitch, UiTextarea } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { cn } from '@/lib/utils'
import type { AiConfig, CustomSearchEngine, SaveSiteSettingsRequest } from '@/types/models'

const route = useRoute()
const router = useRouter()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)

type SiteTab = 'basic' | 'appearance' | 'engines' | 'ai'
const SITE_TABS: Array<{ id: SiteTab; label: string }> = [
  { id: 'basic', label: '基础与品牌' },
  { id: 'appearance', label: '壁纸与网络' },
  { id: 'engines', label: '搜索引擎' },
  { id: 'ai', label: 'AI 助手' },
]
function parseSiteTab(raw: unknown): SiteTab {
  return raw === 'appearance' || raw === 'engines' || raw === 'ai' ? raw : 'basic'
}
const activeTab = ref<SiteTab>(parseSiteTab(route.query.tab))
watch(() => route.query.tab, (next) => {
  activeTab.value = parseSiteTab(next)
})
function selectTab(tab: SiteTab) {
  activeTab.value = tab
  const nextQuery = { ...route.query }
  if (tab === 'basic') delete nextQuery.tab
  else nextQuery.tab = tab
  void router.replace({ query: nextQuery })
}

const CACHE_KEY = 'nesthub-portal-cache'
const LOGO_ACCEPT = '.png,.jpg,.jpeg,.gif,.svg,.webp'

const ready = ref(false)
const loadError = ref('')
const loading = ref(false)
const saving = ref(false)
const uploading = ref(false)
const uploadingWallpaper = ref(false)
const logoInputRef = ref<HTMLInputElement | null>(null)
const wallpaperInputRef = ref<HTMLInputElement | null>(null)
const form = ref<SaveSiteSettingsRequest>({
  title: '',
  subtitle: '',
  description: '',
  logoText: '',
  logoUrl: '',
  searchPlaceholder: '',
  footerText: '',
  themeName: 'default2',
  mobileThemeName: 'default2',
  logoMode: 'compact',
  showBottomDock: true,
  wallpaperMode: 'none',
  wallpaperUrl: '',
  wallpaperBlur: 0,
  wallpaperOverlay: 30,
  intranetProbeUrl: '',
  intranetAutoSwitch: false,
  allowSubmissions: false,
})
const aiConfig = ref<AiConfig & { apiKey: string; clearApiKey: boolean; customPrompt: string }>({
  enabled: false,
  baseUrl: 'https://api.openai.com/v1',
  model: 'gpt-4o-mini',
  hasApiKey: false,
  apiKey: '',
  clearApiKey: false,
  customPrompt: '',
})
const AI_PROMPT_PRESETS = [
  { label: '极简中文风格', text: '分类名与简介使用简洁中文，不超过 20 字；英文知名产品保留原名（如 GitHub、Docker、Cloudflare）。' },
  { label: '严控一级 ≤ 8 个', text: '一级分类严格控制在 8 个以内，细分领域作为二级子分类收纳，避免首页侧栏过长。' },
  { label: '技术开发导向', text: '优先按「常用导航 / 工作开发 / AI 工具 / 自建运维 / 资料文档」组织分类，技术标签用简短英文缩写（如 VPS、PVE、Docker、AI）。' },
  { label: '保守不乱移', text: '优先复用现有分类，仅在分类明显错放或重复冗余时再移动或合并，尽量保持用户原有习惯。' },
]
function appendAiPreset(text: string) {
  const cur = aiConfig.value.customPrompt.trim()
  if (cur.includes(text)) return
  aiConfig.value.customPrompt = cur ? `${cur}\n${text}` : text
}
const aiSaving = ref(false)
const aiTesting = ref(false)
const wallpaperModes = [
  { value: 'none', title: '关闭壁纸', description: '使用主题原生背景色或渐变' },
  { value: 'bing', title: '每日必应壁纸', description: '服务端缓存每日高清摄影图' },
  { value: 'custom', title: '自定义壁纸', description: '上传个人图片或填写外部图片地址' },
]
const customEngines = ref<CustomSearchEngine[]>([])
const savedEnginesSnapshot = ref('[]')
const enginesSaving = ref(false)
const newEngineName = ref('')
const newEngineTemplate = ref('')
const enginesDirty = computed(() => ready.value && JSON.stringify(customEngines.value) !== savedEnginesSnapshot.value)

const ENGINE_PRESETS: Array<{ name: string; urlTemplate: string }> = [
  { name: 'GitHub', urlTemplate: 'https://github.com/search?q={q}' },
  { name: 'MDN', urlTemplate: 'https://developer.mozilla.org/zh-CN/search?q={q}' },
  { name: 'npm', urlTemplate: 'https://www.npmjs.com/search?q={q}' },
  { name: 'Docker Hub', urlTemplate: 'https://hub.docker.com/search?q={q}' },
  { name: '知乎', urlTemplate: 'https://www.zhihu.com/search?type=content&q={q}' },
]
/** 最近一次读取或保存成功的表单快照，用于未保存提示与放弃修改。 */
const snapshot = ref('')
const dirty = computed(() => ready.value && JSON.stringify(form.value) !== snapshot.value)

const logoModes = [
  { value: 'compact', title: '紧凑模式', description: '图标 + 站点标题并排显示' },
  { value: 'full', title: '全幅模式', description: 'Logo 图片填充整个品牌区域' },
]

function takeSnapshot() {
  snapshot.value = JSON.stringify(form.value)
}

/** 通知后台布局刷新左上角品牌信息，仅在编辑本人站点时触发。 */
function notifySiteUpdated(site: Pick<SaveSiteSettingsRequest, 'title' | 'logoUrl' | 'logoText'>) {
  window.dispatchEvent(new CustomEvent('nesthub-site-updated', {
    detail: { title: site.title, logoUrl: site.logoUrl, logoText: site.logoText },
  }))
}

let requestId = 0
onBeforeUnmount(() => { ++requestId })
async function load() {
  const currentRequest = ++requestId
  loading.value = true
  loadError.value = ''

  try {
    const [result, ai] = await Promise.all([
      getSiteSettings(targetTenantId.value),
      getAiConfig(targetTenantId.value).catch(() => null),
    ])
    if (currentRequest !== requestId) return
    form.value = {
      ...result,
      wallpaperMode: result.wallpaperMode || 'none',
      wallpaperUrl: result.wallpaperUrl || '',
      wallpaperBlur: result.wallpaperBlur ?? 0,
      wallpaperOverlay: result.wallpaperOverlay ?? 30,
      intranetProbeUrl: result.intranetProbeUrl || '',
      intranetAutoSwitch: Boolean(result.intranetAutoSwitch),
      allowSubmissions: Boolean(result.allowSubmissions),
    }
    if (ai) {
      aiConfig.value = { ...ai, customPrompt: ai.customPrompt || '', apiKey: '', clearApiKey: false }
    } else {
      aiConfig.value = { enabled: false, baseUrl: '', model: '', hasApiKey: false, apiKey: '', clearApiKey: false, customPrompt: '' }
    }
    customEngines.value = (result.customSearchEngines ?? []).map(item => ({ ...item }))
    savedEnginesSnapshot.value = JSON.stringify(customEngines.value)
    takeSnapshot()
    ready.value = true
  } catch (error: any) {
    if (currentRequest === requestId) loadError.value = error?.response?.data?.message || '获取站点设置失败。'
  } finally {
    if (currentRequest === requestId) loading.value = false
  }
}

async function submit() {
  if (!ready.value || loading.value || saving.value || uploading.value) return
  const currentRequest = requestId
  const tenant = targetTenantId.value
  saving.value = true

  try {
    const saved = await updateSiteSettings(form.value, tenant)
    localStorage.removeItem(CACHE_KEY)
    if (currentRequest !== requestId || tenant !== targetTenantId.value) return
    form.value = saved
    takeSnapshot()
    if (!tenant) notifySiteUpdated(saved)
    toast.success('站点设置已保存。')
  } catch (error: any) {
    if (currentRequest === requestId) toast.error(error?.response?.data?.message || '站点设置保存失败。')
  } finally {
    if (currentRequest === requestId) saving.value = false
  }
}

function discardChanges() {
  if (snapshot.value) form.value = JSON.parse(snapshot.value)
}

function chooseLogo() {
  if (saving.value || uploading.value) return
  logoInputRef.value?.click()
}

function chooseWallpaper() {
  if (saving.value || uploadingWallpaper.value) return
  wallpaperInputRef.value?.click()
}

async function handleWallpaperChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || uploadingWallpaper.value) return
  if (file.size > 5 * 1024 * 1024) {
    toast.warning('壁纸图片不能超过 5 MiB。')
    return
  }
  uploadingWallpaper.value = true
  try {
    const url = await uploadWallpaper(file, targetTenantId.value)
    form.value.wallpaperMode = 'custom'
    form.value.wallpaperUrl = url
    toast.success('壁纸已上传，请点击「保存站点设置」使其生效。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '壁纸上传失败。')
  } finally {
    uploadingWallpaper.value = false
  }
}

async function saveAiSettings() {
  if (aiSaving.value) return
  const currentRequest = requestId
  const tenant = targetTenantId.value
  aiSaving.value = true
  try {
    const saved = await updateAiConfig(
      {
        enabled: aiConfig.value.enabled,
        baseUrl: aiConfig.value.baseUrl.trim(),
        model: aiConfig.value.model.trim(),
        apiKey: aiConfig.value.apiKey.trim() || undefined,
        clearApiKey: aiConfig.value.clearApiKey,
        customPrompt: aiConfig.value.customPrompt.trim(),
      },
      tenant,
    )
    if (currentRequest !== requestId || tenant !== targetTenantId.value) return
    aiConfig.value = { ...saved, customPrompt: saved.customPrompt || '', apiKey: '', clearApiKey: false }
    toast.success('AI 智能整理配置已保存。')
  } catch (error: any) {
    if (currentRequest === requestId && tenant === targetTenantId.value) {
      toast.error(error?.response?.data?.message || '保存 AI 配置失败。')
    }
  } finally {
    if (currentRequest === requestId) aiSaving.value = false
  }
}

async function runAiTest() {
  if (aiTesting.value) return
  const currentRequest = requestId
  const tenant = targetTenantId.value
  aiTesting.value = true
  try {
    const res = await testAiConfig(tenant)
    if (currentRequest !== requestId || tenant !== targetTenantId.value) return
    if (res.ok) toast.success(`${res.message || 'AI 接口连接成功'}（${res.latencyMs}ms）`)
    else toast.error(res.message || 'AI 接口连接测试失败')
  } catch (error: any) {
    if (currentRequest === requestId && tenant === targetTenantId.value) {
      toast.error(error?.response?.data?.message || 'AI 接口测试失败。')
    }
  } finally {
    if (currentRequest === requestId) aiTesting.value = false
  }
}

async function handleLogoChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || saving.value || uploading.value) return
  const currentRequest = requestId
  const tenant = targetTenantId.value
  uploading.value = true

  try {
    const url = await uploadLogo(file, tenant)
    localStorage.removeItem(CACHE_KEY)
    if (currentRequest !== requestId || tenant !== targetTenantId.value) return
    form.value.logoUrl = url
    // 上传接口已持久化 Logo：同步快照中的 logoUrl，避免“放弃更改”回退到已被替换的旧 Logo；
    // 标题与文字仍取最近一次保存的值，避免展示未保存的草稿。
    const persisted = snapshot.value ? JSON.parse(snapshot.value) as SaveSiteSettingsRequest : { ...form.value }
    persisted.logoUrl = url
    snapshot.value = JSON.stringify(persisted)
    if (!tenant) notifySiteUpdated(persisted)
    toast.success('Logo 上传成功。')
  } catch (error: any) {
    if (currentRequest === requestId) toast.error(error?.response?.data?.message || 'Logo 上传失败。')
  } finally {
    if (currentRequest === requestId) uploading.value = false
  }
}

function removeLogo() {
  form.value.logoUrl = ''
}

function makeEngineId(name: string): string {
  // Keep <= 19 chars so it fits default_search_engine VARCHAR(20) and matches ^[a-zA-Z0-9_-]{1,32}$.
  const slug = name.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 12)
  const suffix = Math.random().toString(36).slice(2, 6)
  return `c-${slug || 'eng'}-${suffix}`
}

function addCustomEngine(preset?: { name: string; urlTemplate: string }) {
  const name = (preset ? preset.name : newEngineName.value).trim()
  const urlTemplate = (preset ? preset.urlTemplate : newEngineTemplate.value).trim()
  if (!name) {
    toast.warning('请填写搜索引擎名称。')
    return
  }
  if (!/^https?:\/\//i.test(urlTemplate) || !urlTemplate.includes('{q}')) {
    toast.warning('搜索地址模板需以 http:// 或 https:// 开头，且包含 {q} 占位符。')
    return
  }
  if (customEngines.value.length >= 20) {
    toast.warning('最多添加 20 个自定义搜索引擎。')
    return
  }
  if (customEngines.value.some(item => item.urlTemplate === urlTemplate)) {
    toast.info('该搜索模板已存在。')
    return
  }
  customEngines.value.push({ id: makeEngineId(name), name, urlTemplate })
  if (!preset) {
    newEngineName.value = ''
    newEngineTemplate.value = ''
  }
}

function removeCustomEngine(index: number) {
  customEngines.value.splice(index, 1)
}

async function saveCustomEngines() {
  if (!ready.value || enginesSaving.value) return
  for (const engine of customEngines.value) {
    if (!engine.name.trim()) {
      toast.warning('搜索引擎名称不能为空。')
      return
    }
    if (!/^https?:\/\//i.test(engine.urlTemplate.trim()) || !engine.urlTemplate.includes('{q}')) {
      toast.warning(`「${engine.name}」的搜索地址模板必须以 http(s):// 开头并包含 {q}。`)
      return
    }
  }
  const tenant = targetTenantId.value
  enginesSaving.value = true
  try {
    const saved = await updateCustomSearchEngines(
      customEngines.value.map(item => ({
        id: item.id,
        name: item.name.trim(),
        urlTemplate: item.urlTemplate.trim(),
        icon: item.icon?.trim() || undefined,
      })),
      tenant,
    )
    localStorage.removeItem(CACHE_KEY)
    if (tenant !== targetTenantId.value) return
    customEngines.value = saved.map(item => ({ ...item }))
    savedEnginesSnapshot.value = JSON.stringify(customEngines.value)
    toast.success('自定义搜索引擎已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '保存自定义搜索引擎失败。')
  } finally {
    enginesSaving.value = false
  }
}

watch(targetTenantId, () => {
  ready.value = false
  saving.value = false
  uploading.value = false
  uploadingWallpaper.value = false
  aiSaving.value = false
  aiTesting.value = false
  aiConfig.value = { enabled: false, baseUrl: '', model: '', hasApiKey: false, apiKey: '', clearApiKey: false, customPrompt: '' }
  void load()
}, { immediate: true })

const cardClass = 'rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] shadow-[0_1px_2px_rgba(17,32,30,0.04)]'
const labelClass = 'text-[13px] font-medium text-[var(--ui-text)]'
const hintClass = 'text-xs leading-relaxed text-[var(--ui-text-subtle)]'
</script>

<template>
  <div class="relative mx-auto grid w-full max-w-4xl gap-5">
    <header class="flex flex-col gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <h1 class="text-xl font-semibold tracking-tight text-[var(--ui-text)] sm:text-2xl">{{ targetTenantId ? '公共站点设置' : '站点设置' }}</h1>
          <UiBadge v-if="targetTenantId" variant="accent">公共空间</UiBadge>
        </div>
        <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">按模块管理品牌 Logo、首页壁纸、内外网探测、自定义搜索引擎与 AI 助手。</p>
      </div>
      <div
        role="tablist"
        aria-label="站点设置分组"
        class="inline-flex w-full flex-wrap gap-1 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-1 sm:w-fit"
      >
        <button
          v-for="tab in SITE_TABS"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          :class="cn(
            'inline-flex h-8.5 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] px-3 text-[13px] font-medium transition-all sm:flex-none',
            activeTab === tab.id
              ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs'
              : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]',
          )"
          @click="selectTab(tab.id)"
        >
          <span>{{ tab.label }}</span>
          <span
            v-if="(tab.id === 'basic' || tab.id === 'appearance') && dirty"
            class="size-1.5 rounded-full bg-[var(--ui-warning)]"
            title="有未保存的站点设置更改"
            aria-hidden="true"
          />
          <span
            v-else-if="tab.id === 'engines' && enginesDirty"
            class="size-1.5 rounded-full bg-[var(--ui-warning)]"
            title="有未保存的搜索引擎更改"
            aria-hidden="true"
          />
          <span
            v-else-if="tab.id === 'ai' && aiConfig.enabled"
            class="size-1.5 rounded-full bg-[var(--ui-success)]"
            title="AI 助手已启用"
            aria-hidden="true"
          />
        </button>
      </div>
    </header>

    <AdminLoadNotice :message="loadError" :loading="loading" @retry="load" />

    <div v-if="loading && !ready" :class="cn(cardClass, 'flex min-h-60 items-center justify-center')">
      <UiSpinner label="正在加载站点设置…" />
    </div>

    <form v-if="ready" v-show="activeTab === 'basic' || activeTab === 'appearance'" class="relative grid gap-5" @submit.prevent="submit">
      <UiSpinner v-if="loading" overlay label="正在刷新…" />

      <!-- 基础信息 -->
      <section v-show="activeTab === 'basic'" :class="cardClass" aria-labelledby="site-basic-title">
        <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Type class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="site-basic-title" class="text-[15px] font-semibold text-[var(--ui-text)]">基础信息</h2>
            <p :class="hintClass">站点名称与描述，会显示在前台页面与浏览器标签中。</p>
          </div>
        </div>
        <div class="grid grid-cols-1 gap-5 p-4 sm:grid-cols-2 sm:p-6">
          <div class="grid content-start gap-1.5">
            <label for="site-title" :class="labelClass">站点标题</label>
            <UiInput class="h-10 sm:h-9" id="site-title" v-model="form.title" placeholder="例如 我的导航" />
          </div>
          <div class="grid content-start gap-1.5">
            <label for="site-subtitle" :class="labelClass">副标题</label>
            <UiInput class="h-10 sm:h-9" id="site-subtitle" v-model="form.subtitle" placeholder="留空则不显示副标题" />
          </div>
          <div class="grid gap-1.5 sm:col-span-2">
            <label for="site-description" :class="labelClass">站点描述</label>
            <UiTextarea id="site-description" v-model="form.description" :rows="3" placeholder="简要介绍这个导航站，用于搜索引擎描述" />
          </div>
        </div>
      </section>

      <!-- 品牌与 Logo -->
      <section v-show="activeTab === 'basic'" :class="cardClass" aria-labelledby="site-brand-title">
        <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><LayoutPanelTop class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="site-brand-title" class="text-[15px] font-semibold text-[var(--ui-text)]">品牌与 Logo</h2>
            <p :class="hintClass">支持 PNG / JPG / GIF / SVG / WebP，未上传图片时使用备用文字。</p>
          </div>
        </div>
        <div class="grid gap-6 p-4 sm:p-6">
          <div class="flex flex-col gap-4 sm:flex-row sm:items-center">
            <div
              class="flex h-24 w-full shrink-0 items-center justify-center overflow-hidden rounded-xl border border-[var(--ui-border)] bg-[conic-gradient(#eef2f1_25%,#ffffff_0_50%,#eef2f1_0_75%,#ffffff_0)] [background-size:16px_16px] p-3 sm:w-60"
            >
              <img v-if="form.logoUrl" :src="form.logoUrl" alt="Logo 预览" class="max-h-full max-w-full object-contain" />
              <span v-else class="flex flex-col items-center gap-1 text-xs text-[var(--ui-text-subtle)]">
                <ImageUp class="size-5" aria-hidden="true" />暂无 Logo
              </span>
            </div>
            <div class="grid min-w-0 gap-2">
              <div class="flex flex-wrap items-center gap-2">
                <input ref="logoInputRef" type="file" :accept="LOGO_ACCEPT" class="sr-only" tabindex="-1" aria-hidden="true" @change="handleLogoChange" />
                <UiButton variant="outline" size="sm" class="h-10 flex-1 sm:h-8 sm:flex-none" :loading="uploading" :disabled="saving" @click="chooseLogo">
                  <ImageUp v-if="!uploading" class="size-3.5" aria-hidden="true" />{{ form.logoUrl ? '更换 Logo' : '上传 Logo' }}
                </UiButton>
                <UiButton v-if="form.logoUrl" variant="danger-outline" size="sm" class="h-10 flex-1 sm:h-8 sm:flex-none" :disabled="uploading || saving" @click="removeLogo">
                  <Trash2 class="size-3.5" aria-hidden="true" />删除 Logo
                </UiButton>
              </div>
              <p :class="hintClass">建议使用透明背景图片，高度不低于 80px。</p>
            </div>
          </div>

          <div class="grid gap-1.5 sm:max-w-sm">
            <label for="site-logo-text" :class="labelClass">Logo 备用文字</label>
            <UiInput class="h-10 sm:h-9" id="site-logo-text" v-model="form.logoText" placeholder="图片无法显示时展示的文字" />
          </div>

          <fieldset class="grid gap-2">
            <legend :class="cn(labelClass, 'mb-2')">Logo 显示模式</legend>
            <div class="grid gap-3 sm:grid-cols-2">
              <label
                v-for="mode in logoModes"
                :key="mode.value"
                :class="cn(
                  'relative flex min-h-10 cursor-pointer items-start gap-3 rounded-xl border p-3.5 transition-colors has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-[var(--ui-ring)]',
                  form.logoMode === mode.value
                    ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]'
                    : 'border-[var(--ui-border)] hover:border-[var(--ui-border-strong)] hover:bg-[var(--ui-subtle)]',
                )"
              >
                <input v-model="form.logoMode" type="radio" name="logo-mode" :value="mode.value" class="sr-only" />
                <span
                  :class="cn(
                    'mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border transition-colors',
                    form.logoMode === mode.value ? 'border-[var(--ui-accent)] bg-[var(--ui-accent)]' : 'border-[var(--ui-border-strong)] bg-[var(--ui-bg)]',
                  )"
                  aria-hidden="true"
                >
                  <span v-if="form.logoMode === mode.value" class="size-1.5 rounded-full bg-white" />
                </span>
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">{{ mode.title }}</span>
                  <span class="mt-0.5 block text-xs text-[var(--ui-text-subtle)]">{{ mode.description }}</span>
                </span>
              </label>
            </div>
          </fieldset>
        </div>
      </section>

      <!-- 搜索与界面偏好 -->
      <section v-show="activeTab === 'basic'" :class="cardClass" aria-labelledby="site-ui-title">
        <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Search class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="site-ui-title" class="text-[15px] font-semibold text-[var(--ui-text)]">搜索与界面偏好</h2>
            <p :class="hintClass">调整搜索框提示、页脚文字与底部按钮区。</p>
          </div>
        </div>
        <div class="grid grid-cols-1 gap-5 p-4 sm:grid-cols-2 sm:p-6">
          <div class="grid content-start gap-1.5">
            <label for="site-search" :class="labelClass">搜索提示词</label>
            <UiInput class="h-10 sm:h-9" id="site-search" v-model="form.searchPlaceholder" placeholder="例如 搜索书签或网页" />
          </div>
          <div class="grid content-start gap-1.5">
            <label for="site-footer" :class="labelClass">页脚文案</label>
            <UiInput class="h-10 sm:h-9" id="site-footer" v-model="form.footerText" placeholder="例如 © 2026 NestHub" />
          </div>
          <div class="flex items-center justify-between gap-3 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:col-span-2 sm:gap-4">
            <div class="min-w-0">
              <p :class="labelClass">底部按钮区</p>
              <p :class="hintClass">控制前台页面底部按钮区是否显示。</p>
            </div>
            <UiSwitch v-model="form.showBottomDock" class="min-h-10 shrink-0" active-text="显示" inactive-text="隐藏" />
          </div>
          <div class="flex items-center justify-between gap-3 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:col-span-2 sm:gap-4">
            <div class="min-w-0">
              <p :class="labelClass">访客「推荐好站」投稿箱</p>
              <p :class="hintClass">开启后门户页脚显示投稿入口，访客推荐的网址将进入后台「投稿审核」待审队列。</p>
            </div>
            <UiSwitch v-model="form.allowSubmissions" class="min-h-10 shrink-0" active-text="开启" inactive-text="关闭" />
          </div>
        </div>
      </section>

      <!-- 自定义壁纸与磨砂 -->
      <section v-show="activeTab === 'appearance'" :class="cardClass" aria-labelledby="site-wallpaper-title">
        <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Image class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="site-wallpaper-title" class="text-[15px] font-semibold text-[var(--ui-text)]">首页壁纸与磨砂通透度</h2>
            <p :class="hintClass">支持上传个人高清壁纸或开启每日必应图，配合磨砂模糊与暗角遮罩保持卡片清晰可读。</p>
          </div>
        </div>
        <div class="grid gap-5 p-4 sm:p-6">
          <div class="grid gap-3 sm:grid-cols-3">
            <label
              v-for="mode in wallpaperModes"
              :key="mode.value"
              :class="cn(
                'relative flex cursor-pointer items-start gap-2.5 rounded-xl border p-3 transition-colors',
                form.wallpaperMode === mode.value
                  ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]'
                  : 'border-[var(--ui-border)] hover:border-[var(--ui-border-strong)]',
              )"
            >
              <input v-model="form.wallpaperMode" type="radio" name="wallpaper-mode" :value="mode.value" class="sr-only" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium text-[var(--ui-text)]">{{ mode.title }}</span>
                <span class="mt-0.5 block text-xs text-[var(--ui-text-subtle)]">{{ mode.description }}</span>
              </span>
            </label>
          </div>

          <div v-if="form.wallpaperMode === 'custom'" class="grid gap-2.5">
            <label for="site-wallpaper-url" :class="labelClass">壁纸地址或上传图片（最大 5 MiB）</label>
            <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
              <UiInput id="site-wallpaper-url" v-model="form.wallpaperUrl" class="min-w-0 flex-1 h-10 sm:h-9" placeholder="/uploads/... 或 https://..." />
              <input ref="wallpaperInputRef" type="file" accept=".png,.jpg,.jpeg,.webp,.gif" class="sr-only" @change="handleWallpaperChange" />
              <UiButton type="button" variant="outline" class="h-10 shrink-0 sm:h-9" :loading="uploadingWallpaper" @click="chooseWallpaper">
                <ImageUp v-if="!uploadingWallpaper" class="size-4" aria-hidden="true" />上传壁纸
              </UiButton>
            </div>
          </div>

          <div v-if="form.wallpaperMode && form.wallpaperMode !== 'none'" class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-1.5">
              <div class="flex items-center justify-between text-xs">
                <label for="site-wallpaper-blur" :class="labelClass">背景模糊度</label>
                <span class="tabular-nums text-[var(--ui-text-subtle)]">{{ form.wallpaperBlur ?? 0 }} px</span>
              </div>
              <input id="site-wallpaper-blur" v-model.number="form.wallpaperBlur" type="range" min="0" max="30" step="1" class="w-full accent-[var(--ui-accent)]" />
            </div>
            <div class="grid gap-1.5">
              <div class="flex items-center justify-between text-xs">
                <label for="site-wallpaper-overlay" :class="labelClass">暗色遮罩浓度</label>
                <span class="tabular-nums text-[var(--ui-text-subtle)]">{{ form.wallpaperOverlay ?? 30 }}%</span>
              </div>
              <input id="site-wallpaper-overlay" v-model.number="form.wallpaperOverlay" type="range" min="0" max="85" step="5" class="w-full accent-[var(--ui-accent)]" />
            </div>
          </div>
        </div>
      </section>

      <!-- 内外网自动探测切换 -->
      <section v-show="activeTab === 'appearance'" :class="cardClass" aria-labelledby="site-intranet-title">
        <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Wifi class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="site-intranet-title" class="text-[15px] font-semibold text-[var(--ui-text)]">内网 / 外网自动探测切换</h2>
            <p :class="hintClass">打开门户时由浏览器端 400ms 轻量探测指定内网地址，连通时自动优先使用书签的备用内网链接。</p>
          </div>
        </div>
        <div class="grid gap-4 p-4 sm:p-6">
          <div class="flex items-center justify-between gap-3 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3">
            <div class="min-w-0">
              <p :class="labelClass">启用自动切换</p>
              <p :class="hintClass">仍可在门户顶部随时手动覆盖切换。</p>
            </div>
            <UiSwitch v-model="form.intranetAutoSwitch" active-text="开启" inactive-text="关闭" />
          </div>
          <div class="grid gap-1.5">
            <label for="site-intranet-probe" :class="labelClass">内网探测地址</label>
            <UiInput
              id="site-intranet-probe"
              v-model="form.intranetProbeUrl"
              class="h-10 sm:h-9"
              placeholder="例如 http://192.168.1.2:5186/health 或局域网路由器地址"
            />
          </div>
        </div>
      </section>

      <!-- Save bar -->
      <div
        class="sticky bottom-[calc(4.5rem+env(safe-area-inset-bottom,0px))] z-10 flex flex-col gap-2.5 rounded-2xl border border-[var(--ui-border)] bg-[color-mix(in_srgb,var(--ui-surface)_90%,transparent)] px-4 py-3 shadow-[0_12px_32px_-16px_rgba(17,32,30,0.35)] backdrop-blur-md sm:flex-row sm:flex-wrap sm:items-center sm:justify-between sm:gap-3 sm:px-5 lg:bottom-4"
      >
        <UiBadge v-if="dirty" variant="warning" dot class="self-start sm:self-auto">有未保存的更改</UiBadge>
        <span v-else class="inline-flex items-center gap-1.5 text-xs text-[var(--ui-text-subtle)]">
          <Check class="size-3.5 text-[var(--ui-success)]" aria-hidden="true" />所有更改已保存
        </span>
        <div class="flex items-center gap-2">
          <UiButton v-if="dirty" variant="ghost" size="md" class="h-10 flex-1 sm:h-9 sm:flex-none" :disabled="saving || uploading" @click="discardChanges">
            <Undo2 class="size-4" aria-hidden="true" />放弃更改
          </UiButton>
          <UiButton type="submit" variant="primary" size="md" class="h-10 flex-1 sm:h-9 sm:flex-none" :loading="saving" :disabled="uploading">
            <Save v-if="!saving" class="size-4" aria-hidden="true" />保存站点设置
          </UiButton>
        </div>
      </div>
    </form>

    <!-- 自定义搜索引擎管理 -->
    <section v-if="ready" v-show="activeTab === 'engines'" :class="cardClass" aria-labelledby="custom-engines-title">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Globe class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="custom-engines-title" class="text-[15px] font-semibold text-[var(--ui-text)]">自定义搜索引擎</h2>
            <p :class="hintClass">添加内部 Wiki、代码仓库、文档站或私有搜索入口，前台搜索栏与 Ctrl+K 命令面板均可直接切换使用。</p>
          </div>
        </div>
        <UiBadge :variant="enginesDirty ? 'warning' : 'default'" dot>{{ enginesDirty ? '有未保存更改' : `${customEngines.length} 个` }}</UiBadge>
      </div>

      <div class="grid gap-4 p-4 sm:p-6">
        <div class="flex flex-wrap items-center gap-1.5">
          <span class="text-xs text-[var(--ui-text-subtle)]">快速添加：</span>
          <button
            v-for="preset in ENGINE_PRESETS"
            :key="preset.name"
            type="button"
            class="inline-flex items-center gap-1 rounded-full border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-2.5 py-1 text-xs font-medium text-[var(--ui-text-muted)] transition-colors hover:border-[var(--ui-accent)] hover:text-[var(--ui-accent)] cursor-pointer"
            @click="addCustomEngine(preset)"
          >
            <Plus class="size-3" aria-hidden="true" />{{ preset.name }}
          </button>
        </div>

        <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-[160px_1fr_auto]">
          <UiInput v-model="newEngineName" placeholder="名称（如 内网 Wiki）" aria-label="搜索引擎名称" class="h-10 sm:h-9" />
          <UiInput
            v-model="newEngineTemplate"
            placeholder="地址模板（含 {q}，如 https://wiki.local/search?q={q}）"
            aria-label="搜索地址模板"
            class="h-10 sm:h-9"
            @enter="addCustomEngine()"
          />
          <UiButton variant="outline" class="h-10 sm:h-9" @click="addCustomEngine()">
            <Plus class="size-4" aria-hidden="true" />添加
          </UiButton>
        </div>

        <ul v-if="customEngines.length" class="divide-y divide-[var(--ui-border)] rounded-xl border border-[var(--ui-border)]">
          <li
            v-for="(engine, index) in customEngines"
            :key="engine.id"
            class="grid grid-cols-1 gap-2 p-3 sm:grid-cols-[160px_1fr_auto] sm:items-center"
          >
            <UiInput v-model="engine.name" aria-label="引擎名称" class="h-9" />
            <UiInput v-model="engine.urlTemplate" aria-label="地址模板" class="h-9 font-mono text-xs" />
            <UiButton
              size="icon"
              variant="ghost"
              class="justify-self-end text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)]"
              aria-label="删除搜索引擎"
              @click="removeCustomEngine(index)"
            >
              <Trash2 class="size-4" aria-hidden="true" />
            </UiButton>
          </li>
        </ul>
        <p v-else :class="hintClass">暂未配置自定义搜索引擎。使用上方「快速添加」或手动填写包含 <code>{q}</code> 占位符的搜索地址。</p>
      </div>

      <div class="flex justify-end border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:px-6 rounded-b-2xl">
        <UiButton
          variant="primary"
          size="md"
          class="h-10 w-full sm:h-9 sm:w-auto"
          :loading="enginesSaving"
          :disabled="!enginesDirty"
          @click="saveCustomEngines"
        >
          <Save v-if="!enginesSaving" class="size-4" aria-hidden="true" />保存搜索引擎
        </UiButton>
      </div>
    </section>

    <!-- AI 智能整理助手（可选 BYOK） -->
    <section v-if="ready" v-show="activeTab === 'ai'" :class="cardClass" aria-labelledby="ai-config-title">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Wand2 class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="ai-config-title" class="text-[15px] font-semibold text-[var(--ui-text)]">AI 智能整理助手（BYOK）</h2>
            <p :class="hintClass">可选接入任意 OpenAI 兼容接口，用于单条书签「AI 整理」与链接管理页「AI 整站整理」；未开启时零外部请求。</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-1.5">
          <UiBadge v-if="aiConfig.inherited" variant="accent">已自动复用超管 AI 配置</UiBadge>
          <UiBadge :variant="aiConfig.enabled ? 'success' : 'default'" dot>{{ aiConfig.enabled ? '已启用' : '未启用' }}</UiBadge>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 p-4 sm:grid-cols-2 sm:p-6">
        <div class="flex items-center justify-between gap-3 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:col-span-2">
          <div class="min-w-0">
            <p :class="labelClass">启用 AI 智能整理</p>
            <p :class="hintClass">开启后，新建/编辑链接的「AI 整理」与后台「AI 整站整理」均可使用。</p>
          </div>
          <UiSwitch v-model="aiConfig.enabled" active-text="开启" inactive-text="关闭" />
        </div>
        <div class="grid gap-1.5 sm:col-span-2">
          <label for="ai-base-url" :class="labelClass">API Base URL</label>
          <UiInput id="ai-base-url" v-model="aiConfig.baseUrl" class="h-10 sm:h-9 font-mono text-xs" placeholder="https://api.openai.com/v1" />
        </div>
        <div class="grid content-start gap-1.5">
          <div class="flex min-h-5 items-center justify-between">
            <label for="ai-model" :class="labelClass">模型名称</label>
          </div>
          <UiInput id="ai-model" v-model="aiConfig.model" class="h-10 sm:h-9 font-mono text-xs" placeholder="gpt-4o-mini / deepseek-chat" />
        </div>
        <div class="grid content-start gap-1.5">
          <div class="flex min-h-5 items-center justify-between gap-2">
            <label for="ai-key" :class="labelClass">API Key</label>
            <UiBadge v-if="aiConfig.hasApiKey" variant="success">已保存密钥</UiBadge>
          </div>
          <UiInput id="ai-key" v-model="aiConfig.apiKey" type="password" autocomplete="off" class="h-10 sm:h-9" :placeholder="aiConfig.hasApiKey ? '留空保持原有密钥' : 'sk-...'" />
        </div>
        <div class="grid gap-2 sm:col-span-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <label for="ai-custom-prompt" :class="labelClass">默认整理偏好（自定义规则，可选）</label>
            <span class="text-[11px] tabular-nums text-[var(--ui-text-subtle)]">{{ aiConfig.customPrompt.length }}/1000</span>
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-xs text-[var(--ui-text-subtle)]">一键填入：</span>
            <button
              v-for="preset in AI_PROMPT_PRESETS"
              :key="preset.label"
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 rounded-full border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-2.5 py-0.5 text-xs font-medium text-[var(--ui-text-muted)] transition-colors hover:border-[var(--ui-accent)] hover:text-[var(--ui-accent)]"
              @click="appendAiPreset(preset.text)"
            >
              <Plus class="size-3" aria-hidden="true" />{{ preset.label }}
            </button>
          </div>
          <UiTextarea
            id="ai-custom-prompt"
            v-model="aiConfig.customPrompt"
            :rows="3"
            :maxlength="1000"
            placeholder="例如：一级分类不超过 8 个；保留 GitHub / Docker 等英文原名；技术类标签统一用简洁缩写。"
          />
          <p :class="hintClass">对单条「AI 整理」、自动整理分类、书签深度整理及标签规范合并全部生效。</p>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:px-6 rounded-b-2xl">
        <UiButton variant="outline" size="sm" :loading="aiTesting" :disabled="!aiConfig.enabled" @click="runAiTest">
          测试连通性
        </UiButton>
        <div class="flex items-center gap-2">
          <UiButton v-if="aiConfig.hasApiKey" variant="ghost" size="sm" :disabled="aiSaving" @click="aiConfig.clearApiKey = true; saveAiSettings()">
            清除密钥
          </UiButton>
          <UiButton variant="primary" size="md" class="h-10 sm:h-9" :loading="aiSaving" @click="saveAiSettings">
            <Save v-if="!aiSaving" class="size-4" aria-hidden="true" />保存 AI 配置
          </UiButton>
        </div>
      </div>
    </section>
  </div>
</template>
