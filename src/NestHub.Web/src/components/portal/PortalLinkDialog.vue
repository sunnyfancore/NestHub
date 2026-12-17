<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Check, ClipboardPaste, ImageUp, Sparkles, Wand2, X } from 'lucide-vue-next'
import { suggestLinkWithAi } from '@/api/admin'
import { fetchLinkMeta, uploadLinkIcon } from '@/api/links'
import { UiButton, UiDialog, UiInput, UiSelect, UiSwitch, UiTextarea } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { ensureFontAwesome, normalizeFaClass } from '@/composables/useFontAwesome'
import type { PortalCategoryOption, PortalLink, SavePortalLinkRequest } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  link?: PortalLink | null
  categoryOptions: PortalCategoryOption[]
  defaultCategoryId?: string | null
  submitting?: boolean
  /** 上传图标时归属的租户（超级管理员维护公共链接时使用） */
  targetTenantId?: string
  /** 新建链接时预填的地址与标题（来自系统分享或 PWA 快捷方式），编辑已有链接时忽略 */
  prefill?: { url: string; title: string } | null
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  submit: [payload: SavePortalLinkRequest]
}>()

const form = ref<SavePortalLinkRequest>({
  categoryId: '',
  title: '',
  url: '',
  standbyUrl: '',
  description: '',
  tags: '',
  iconUrl: '',
  fontIcon: '',
  isPinned: false,
  sortOrder: 100,
  monitorEnabled: false,
})

const errors = ref({ categoryId: '', title: '', url: '', standbyUrl: '' })

const MAX_ICON_BYTES = 512 * 1024
const fetchingMeta = ref(false)
const suggestingAi = ref(false)
const iconCandidates = ref<string[]>([])
const brokenCandidates = ref(new Set<string>())
const uploadingIcon = ref(false)
const iconPreviewFailed = ref(false)
const iconFileRef = ref<HTMLInputElement | null>(null)
let metaRequestId = 0

const busy = computed(() => Boolean(props.submitting) || uploadingIcon.value)
const visibleCandidates = computed(() => iconCandidates.value.filter((icon) => !brokenCandidates.value.has(icon)))
const iconPreview = computed(() => {
  const value = form.value.iconUrl?.trim() || ''
  return /^(https?:\/\/|\/|data:image\/)/i.test(value) ? value : ''
})

watch(() => form.value.iconUrl, () => {
  iconPreviewFailed.value = false
})

const selectOptions = computed(() => {
  const names = new Map(props.categoryOptions.map((option) => [option.id, option.name]))
  return props.categoryOptions.map((option) => {
    const parent = option.parentId && names.get(option.parentId)
    return { label: parent ? `${parent} / ${option.name}` : option.name, value: option.id }
  })
})

watch(
  () => [props.modelValue, props.link, props.defaultCategoryId, props.prefill],
  () => {
    if (!props.modelValue) return
    void ensureFontAwesome().catch(() => {})
    ++metaRequestId
    fetchingMeta.value = false
    iconCandidates.value = []
    brokenCandidates.value = new Set()
    errors.value = { categoryId: '', title: '', url: '', standbyUrl: '' }
    form.value = props.link
      ? {
          categoryId: props.link.categoryId,
          title: props.link.title,
          url: props.link.url,
          standbyUrl: props.link.standbyUrl || '',
          description: props.link.description || '',
          tags: props.link.tags || '',
          iconUrl: props.link.iconUrl || '',
          fontIcon: props.link.fontIcon || '',
          isPinned: props.link.isPinned,
          sortOrder: props.link.sortOrder,
          monitorEnabled: Boolean(props.link.monitorEnabled),
        }
      : {
          categoryId: props.defaultCategoryId || '',
          title: props.prefill?.title || '',
          url: props.prefill?.url || '',
          standbyUrl: '',
          description: '',
          tags: '',
          iconUrl: '',
          fontIcon: '',
          isPinned: false,
          sortOrder: 100,
          monitorEnabled: false,
        }
  },
  { immediate: true },
)

function isValidUrl(value: string): boolean {
  try {
    const parsed = new URL(value)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

const isPrivateContext = computed(() => {
  const byId = new Map(props.categoryOptions.map(o => [o.id, o]))
  const isCatPrivate = (id?: string | null): boolean => {
    if (!id) return false
    const seen = new Set<string>()
    let cur = byId.get(id)
    while (cur && !seen.has(cur.id)) {
      if (cur.isPrivate) return true
      seen.add(cur.id)
      cur = cur.parentId ? byId.get(cur.parentId) : undefined
    }
    return false
  }
  return isCatPrivate(form.value.categoryId) || isCatPrivate(props.link?.categoryId)
})

async function autoSuggestAi() {
  if (isPrivateContext.value) {
    toast.warning('私密分类下的链接不支持使用外部 AI 整理。')
    return
  }
  const url = form.value.url.trim()
  if (!isValidUrl(url)) {
    errors.value.url = '请先输入有效的 URL（需包含 http:// 或 https://）。'
    return
  }
  const requestId = ++metaRequestId
  suggestingAi.value = true
  try {
    const res = await suggestLinkWithAi(
      {
        url,
        title: form.value.title.trim() || undefined,
        description: form.value.description?.trim() || undefined,
        categoryId: form.value.categoryId || undefined,
        linkId: props.link?.id || undefined,
      },
      props.targetTenantId,
    )
    if (requestId !== metaRequestId || !props.modelValue) return
    const updatedParts: string[] = []
    const suggestedTitle = res.title?.trim()
    if (suggestedTitle && (!form.value.title.trim() || /[\s\-_|—·]/.test(form.value.title))) {
      form.value.title = suggestedTitle.slice(0, 120)
      errors.value.title = ''
      updatedParts.push('标题')
    }
    if (res.description?.trim()) {
      form.value.description = res.description.trim().slice(0, 500)
      updatedParts.push('描述')
    }
    if (res.tags?.trim()) {
      form.value.tags = res.tags.trim().slice(0, 255)
      updatedParts.push('标签')
    }
    if (res.suggestedCategoryId && props.categoryOptions.some(o => o.id === res.suggestedCategoryId)) {
      form.value.categoryId = res.suggestedCategoryId
      errors.value.categoryId = ''
    }
    toast.success(`AI 已整理${updatedParts.length ? updatedParts.join('、') : '内容'}${res.suggestedCategoryName ? `，推荐分类「${res.suggestedCategoryName}」` : ''}。`)
  } catch (error: any) {
    if (requestId !== metaRequestId || !props.modelValue) return
    toast.error(error?.response?.data?.message || error?.message || 'AI 整理失败，请先在「站点设置」启用并配置 AI 接口。')
  } finally {
    if (requestId === metaRequestId) suggestingAi.value = false
  }
}

/** 抓取网页元数据：只填充空白的标题与描述，候选图标供用户点选。 */
async function autoFetchMeta() {
  const url = form.value.url.trim()
  if (!isValidUrl(url)) {
    errors.value.url = '请先输入有效的 URL（需包含 http:// 或 https://）。'
    return
  }
  const requestId = ++metaRequestId
  fetchingMeta.value = true
  try {
    const meta = await fetchLinkMeta(url)
    if (requestId !== metaRequestId || !props.modelValue) return
    const filled: string[] = []
    if (!form.value.title.trim() && meta.title?.trim()) {
      form.value.title = meta.title.trim().slice(0, 120)
      errors.value.title = ''
      filled.push('标题')
    }
    if (!form.value.description?.trim() && meta.description?.trim()) {
      form.value.description = meta.description.trim().slice(0, 500)
      filled.push('描述')
    }
    iconCandidates.value = [...new Set((meta.icons || []).filter((icon) => typeof icon === 'string' && icon.trim()))].slice(0, 12)
    brokenCandidates.value = new Set()
    const parts = [filled.length ? `已填充${filled.join('与')}` : '标题与描述已有内容，未覆盖']
    if (iconCandidates.value.length) parts.push(`发现 ${iconCandidates.value.length} 个候选图标`)
    toast.success(`${parts.join('，')}。`)
  } catch (error: any) {
    if (requestId === metaRequestId) toast.error(error?.response?.data?.message || '抓取网页信息失败，请手动填写。')
  } finally {
    if (requestId === metaRequestId) fetchingMeta.value = false
  }
}

function pickCandidate(icon: string) {
  form.value.iconUrl = form.value.iconUrl === icon ? '' : icon
}

function markCandidateBroken(icon: string) {
  brokenCandidates.value = new Set([...brokenCandidates.value, icon])
}

async function uploadIcon(file: File | Blob) {
  if (busy.value) return
  if (!file.type.startsWith('image/')) {
    toast.warning('请选择图片文件。')
    return
  }
  if (file.size > MAX_ICON_BYTES) {
    toast.warning('图标不能超过 512 KB。')
    return
  }
  uploadingIcon.value = true
  try {
    form.value.iconUrl = await uploadLinkIcon(file, props.targetTenantId)
    toast.success('图标已上传。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '图标上传失败。')
  } finally {
    uploadingIcon.value = false
  }
}

function handleIconFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) void uploadIcon(file)
}

/** 在图标区域内直接 Ctrl+V 粘贴图片时上传；粘贴文本则保持默认行为。 */
function handleIconPaste(event: ClipboardEvent) {
  const item = Array.from(event.clipboardData?.items || []).find((entry) => entry.kind === 'file' && entry.type.startsWith('image/'))
  const file = item?.getAsFile()
  if (!file) return
  event.preventDefault()
  void uploadIcon(file)
}

async function pasteIconFromClipboard() {
  if (!navigator.clipboard?.read) {
    toast.info('当前浏览器不支持读取剪贴板，请在图标输入框中按 Ctrl+V 粘贴。')
    return
  }
  try {
    const items = await navigator.clipboard.read()
    for (const item of items) {
      const type = item.types.find((entry) => entry.startsWith('image/'))
      if (type) {
        await uploadIcon(await item.getType(type))
        return
      }
    }
    toast.warning('剪贴板中没有图片。')
  } catch {
    toast.warning('无法读取剪贴板，请允许访问或在图标输入框中按 Ctrl+V 粘贴。')
  }
}

function handleSubmit() {
  if (busy.value) return
  errors.value = { categoryId: '', title: '', url: '', standbyUrl: '' }
  let valid = true
  if (!form.value.categoryId) {
    errors.value.categoryId = '请选择分类。'
    valid = false
  }
  if (!form.value.title.trim()) {
    errors.value.title = '请输入标题。'
    valid = false
  }
  const url = form.value.url.trim()
  if (!url) {
    errors.value.url = '请输入链接地址。'
    valid = false
  } else if (!isValidUrl(url)) {
    errors.value.url = '请输入有效的 URL（需包含 http:// 或 https://）。'
    valid = false
  }
  const standbyUrl = form.value.standbyUrl?.trim() || ''
  if (standbyUrl && !isValidUrl(standbyUrl)) {
    errors.value.standbyUrl = '请输入有效的备用链接（需包含 http:// 或 https://）。'
    valid = false
  }
  if (!valid) return

  const sortOrder = Number(form.value.sortOrder)
  emit('submit', {
    ...form.value,
    title: form.value.title.trim(),
    url,
    standbyUrl,
    description: form.value.description?.trim() || '',
    tags: form.value.tags?.trim() || '',
    iconUrl: form.value.iconUrl?.trim() || '',
    fontIcon: form.value.fontIcon?.trim() || '',
    sortOrder: Number.isFinite(sortOrder) ? Math.max(0, Math.min(9999, Math.round(sortOrder))) : 100,
  })
}
</script>

<template>
  <UiDialog
    :open="modelValue"
    :title="link ? '编辑链接' : '新建链接'"
    max-width="680px"
    :close-on-backdrop="false"
    :prevent-close="Boolean(submitting)"
    @update:open="emit('update:modelValue', $event)"
  >
    <form class="space-y-3.5" @submit.prevent="handleSubmit">
      <div class="grid gap-3.5 sm:grid-cols-2">
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">
            所属分类 <span class="text-[var(--ui-danger)]">*</span>
          </label>
          <UiSelect
            v-model="form.categoryId"
            :options="selectOptions"
            :disabled="submitting"
            placeholder="请选择分类"
            @change="errors.categoryId = ''"
          />
          <p v-if="errors.categoryId" class="m-0 text-xs text-[var(--ui-danger)]">{{ errors.categoryId }}</p>
        </div>

        <div class="space-y-1.5">
          <div class="flex items-center justify-between">
            <label for="link-dlg-title" class="text-[13px] font-medium text-[var(--ui-text)]">
              标题 <span class="text-[var(--ui-danger)]">*</span>
            </label>
            <span class="text-[11px] tabular-nums text-[var(--ui-text-subtle)]">{{ form.title.length }}/120</span>
          </div>
          <UiInput
            id="link-dlg-title"
            v-model="form.title"
            :maxlength="120"
            :disabled="submitting"
            placeholder="站点名称"
            @update:model-value="errors.title = ''"
          />
          <p v-if="errors.title" class="m-0 text-xs text-[var(--ui-danger)]">{{ errors.title }}</p>
        </div>
      </div>

      <div class="space-y-1.5">
        <label for="link-dlg-url" class="block text-[13px] font-medium text-[var(--ui-text)]">
          主链接 <span class="text-[var(--ui-danger)]">*</span>
        </label>
        <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
          <UiInput
            id="link-dlg-url"
            v-model="form.url"
            class="min-w-0 flex-1"
            :maxlength="1024"
            :disabled="submitting"
            placeholder="https://example.com"
            @update:model-value="errors.url = ''"
          />
          <div class="grid grid-cols-2 gap-2 sm:flex sm:shrink-0">
            <UiButton
              class="shrink-0 px-3"
              :loading="fetchingMeta"
              :disabled="submitting || !form.url.trim()"
              title="抓取网页标题、简介与候选图标"
              @click="autoFetchMeta"
            >
              <Sparkles v-if="!fetchingMeta" class="size-4" />抓取
            </UiButton>
            <UiButton
              class="shrink-0 px-3"
              variant="outline"
              :loading="suggestingAi"
              :disabled="submitting || !form.url.trim() || isPrivateContext"
              :title="isPrivateContext ? '私密分类下的链接不支持使用外部 AI 整理' : '使用已配置的 AI 接口自动生成描述、标签并推荐分类'"
              @click="autoSuggestAi"
            >
              <Wand2 v-if="!suggestingAi" class="size-4" />AI 整理
            </UiButton>
          </div>
        </div>
        <p v-if="errors.url" class="m-0 text-xs text-[var(--ui-danger)]">{{ errors.url }}</p>
      </div>

      <div class="space-y-1.5">
        <label for="link-dlg-standby" class="block text-[13px] font-medium text-[var(--ui-text)]">备用链接</label>
        <UiInput
          id="link-dlg-standby"
          v-model="form.standbyUrl"
          :maxlength="1024"
          :disabled="submitting"
          placeholder="可选，适合内外网双地址场景"
          @update:model-value="errors.standbyUrl = ''"
        />
        <p v-if="errors.standbyUrl" class="m-0 text-xs text-[var(--ui-danger)]">{{ errors.standbyUrl }}</p>
      </div>

      <div class="space-y-1.5">
        <div class="flex items-center justify-between">
          <label for="link-dlg-desc" class="text-[13px] font-medium text-[var(--ui-text)]">描述</label>
          <span class="text-[11px] tabular-nums text-[var(--ui-text-subtle)]">{{ (form.description || '').length }}/500</span>
        </div>
        <UiTextarea
          id="link-dlg-desc"
          v-model="form.description"
          :rows="2"
          :maxlength="500"
          :disabled="submitting"
          placeholder="可选，简短补充站点说明"
        />
      </div>

      <div class="space-y-1.5">
        <label class="block text-[13px] font-medium text-[var(--ui-text)]">标签</label>
        <UiInput v-model="form.tags" :disabled="submitting" placeholder="例如：设计、文档、私有" />
      </div>

      <div class="space-y-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-3" @paste="handleIconPaste">
        <div class="flex items-center justify-between gap-2">
          <label for="link-dlg-icon" class="text-[13px] font-medium text-[var(--ui-text)]">图标</label>
          <span class="text-[11px] text-[var(--ui-text-subtle)]">支持上传、粘贴或点选候选</span>
        </div>
        <div class="flex min-w-0 items-center gap-2">
          <span class="grid size-9 shrink-0 place-items-center overflow-hidden rounded-lg border border-[var(--ui-border)] bg-[var(--ui-bg)]">
            <img
              v-if="iconPreview && !iconPreviewFailed"
              :src="iconPreview"
              alt=""
              class="size-6 object-contain"
              referrerpolicy="no-referrer"
              @error="iconPreviewFailed = true"
            />
            <ImageUp v-else class="size-4 text-[var(--ui-text-subtle)]" />
          </span>
          <UiInput
            id="link-dlg-icon"
            v-model="form.iconUrl"
            class="min-w-0 flex-1"
            clearable
            :disabled="busy"
            placeholder="可选，图标地址或粘贴图片"
          />
        </div>
        <input ref="iconFileRef" type="file" accept="image/*" class="sr-only" tabindex="-1" aria-hidden="true" @change="handleIconFile" />
        <div class="grid grid-cols-2 gap-2 sm:flex">
          <UiButton size="sm" class="h-9 sm:h-8" :loading="uploadingIcon" :disabled="busy" @click="iconFileRef?.click()">
            <ImageUp v-if="!uploadingIcon" class="size-4" />上传本地图片
          </UiButton>
          <UiButton size="sm" class="h-9 sm:h-8" :disabled="busy" @click="pasteIconFromClipboard">
            <ClipboardPaste class="size-4" />粘贴剪贴板
          </UiButton>
        </div>
        <div v-if="visibleCandidates.length" class="space-y-1.5">
          <p class="m-0 text-[11px] text-[var(--ui-text-muted)]">候选图标（点击选用）</p>
          <div class="flex flex-wrap gap-2" role="listbox" aria-label="候选图标">
            <button
              v-for="icon in visibleCandidates"
              :key="icon"
              type="button"
              role="option"
              :aria-selected="form.iconUrl === icon"
              :title="icon"
              :disabled="busy"
              class="relative grid size-10 place-items-center rounded-lg border bg-[var(--ui-bg)] transition-colors hover:border-[var(--ui-accent)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] disabled:opacity-50"
              :class="form.iconUrl === icon ? 'border-[var(--ui-accent)] ring-2 ring-[var(--ui-accent-soft)]' : 'border-[var(--ui-border)]'"
              @click="pickCandidate(icon)"
            >
              <img :src="icon" alt="" class="size-6 object-contain" referrerpolicy="no-referrer" loading="lazy" @error="markCandidateBroken(icon)" />
              <span
                v-if="form.iconUrl === icon"
                class="absolute -top-1.5 -right-1.5 grid size-4 place-items-center rounded-full bg-[var(--ui-accent)] text-[var(--ui-accent-fg)]"
              ><Check class="size-3" /></span>
            </button>
            <button
              type="button"
              class="grid size-10 place-items-center rounded-lg border border-dashed border-[var(--ui-border-strong)] text-[var(--ui-text-subtle)] hover:text-[var(--ui-text)]"
              title="收起候选图标"
              aria-label="收起候选图标"
              @click="iconCandidates = []"
            ><X class="size-4" /></button>
          </div>
        </div>
      </div>

      <div class="grid gap-4 sm:grid-cols-3">
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">字体图标</label>
          <UiInput v-model="form.fontIcon" :disabled="submitting" placeholder="star / terminal">
            <template v-if="normalizeFaClass(form.fontIcon)" #prefix>
              <i :class="normalizeFaClass(form.fontIcon)" aria-hidden="true" />
            </template>
          </UiInput>
        </div>

        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">排序值</label>
          <UiInput
            :model-value="form.sortOrder"
            type="number"
            :min="0"
            :max="9999"
            :disabled="submitting"
            @update:model-value="form.sortOrder = Number($event)"
          />
        </div>

        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">置顶显示</label>
          <div class="flex h-9 items-center">
            <UiSwitch v-model="form.isPinned" :disabled="submitting" active-text="已置顶" inactive-text="默认" />
          </div>
        </div>
      </div>

      <div class="flex items-center justify-between gap-3 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3.5 py-2.5">
        <div class="min-w-0">
          <div class="text-[13px] font-medium text-[var(--ui-text)]">卡片实时状态与延迟灯</div>
          <p class="m-0 mt-0.5 text-xs text-[var(--ui-text-muted)]">开启后在门户卡片角标展示最近响应延迟与在线状态（适合自建服务 / Homelab）。</p>
        </div>
        <UiSwitch v-model="form.monitorEnabled" class="shrink-0" :disabled="submitting" />
      </div>
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="submitting" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton variant="primary" :loading="submitting" :disabled="uploadingIcon" @click="handleSubmit">保存</UiButton>
    </template>
  </UiDialog>
</template>
