<script setup lang="ts">
import AdminLoadNotice from '@/components/admin/AdminLoadNotice.vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Check, ImageUp, LayoutPanelTop, Save, Search, Trash2, Type, Undo2 } from 'lucide-vue-next'
import { getSiteSettings, updateSiteSettings, uploadLogo } from '@/api/site'
import { UiBadge, UiButton, UiInput, UiSpinner, UiSwitch, UiTextarea } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { cn } from '@/lib/utils'
import type { SaveSiteSettingsRequest } from '@/types/models'

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)

const CACHE_KEY = 'nesthub-portal-cache'
const LOGO_ACCEPT = '.png,.jpg,.jpeg,.gif,.svg,.webp'

const ready = ref(false)
const loadError = ref('')
const loading = ref(false)
const saving = ref(false)
const uploading = ref(false)
const logoInputRef = ref<HTMLInputElement | null>(null)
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
})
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
    const result = await getSiteSettings(targetTenantId.value)
    if (currentRequest !== requestId) return
    form.value = result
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

watch(targetTenantId, () => { ready.value = false; saving.value = false; uploading.value = false; void load() }, { immediate: true })

const cardClass = 'rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] shadow-[0_1px_2px_rgba(17,32,30,0.04)]'
const labelClass = 'text-[13px] font-medium text-[var(--ui-text)]'
const hintClass = 'text-xs leading-relaxed text-[var(--ui-text-subtle)]'
</script>

<template>
  <div class="relative mx-auto grid w-full max-w-4xl gap-5">
    <header class="flex flex-wrap items-end justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <h1 class="text-xl font-semibold tracking-[-0.01em] text-[var(--ui-text)]">{{ targetTenantId ? '公共站点设置' : '站点设置' }}</h1>
          <UiBadge v-if="targetTenantId" variant="accent">公共租户</UiBadge>
        </div>
        <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">配置前台显示的站点名称、品牌 Logo 与搜索、页脚等界面偏好。</p>
      </div>
    </header>

    <AdminLoadNotice :message="loadError" :loading="loading" @retry="load" />

    <div v-if="loading && !ready" :class="cn(cardClass, 'flex min-h-60 items-center justify-center')">
      <UiSpinner label="正在加载站点设置…" />
    </div>

    <form v-if="ready" class="relative grid gap-5" @submit.prevent="submit">
      <UiSpinner v-if="loading" overlay label="正在刷新…" />

      <!-- 基础信息 -->
      <section :class="cardClass" aria-labelledby="site-basic-title">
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
      <section :class="cardClass" aria-labelledby="site-brand-title">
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
      <section :class="cardClass" aria-labelledby="site-ui-title">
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
  </div>
</template>
