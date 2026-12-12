<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { UiButton, UiDialog, UiInput, UiSelect, UiSwitch, UiTextarea } from '@/components/ui'
import { ensureFontAwesome, normalizeFaClass } from '@/composables/useFontAwesome'
import type { PortalCategoryOption, PortalLink, SavePortalLinkRequest } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  link?: PortalLink | null
  categoryOptions: PortalCategoryOption[]
  defaultCategoryId?: string | null
  submitting?: boolean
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
})

const errors = ref({ categoryId: '', title: '', url: '', standbyUrl: '' })

const selectOptions = computed(() => {
  const names = new Map(props.categoryOptions.map((option) => [option.id, option.name]))
  return props.categoryOptions.map((option) => {
    const parent = option.parentId && names.get(option.parentId)
    return { label: parent ? `${parent} / ${option.name}` : option.name, value: option.id }
  })
})

watch(
  () => [props.modelValue, props.link, props.defaultCategoryId],
  () => {
    if (!props.modelValue) return
    void ensureFontAwesome().catch(() => {})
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
        }
      : {
          categoryId: props.defaultCategoryId || '',
          title: '',
          url: '',
          standbyUrl: '',
          description: '',
          tags: '',
          iconUrl: '',
          fontIcon: '',
          isPinned: false,
          sortOrder: 100,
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

function handleSubmit() {
  if (props.submitting) return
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
    <form class="space-y-4" @submit.prevent="handleSubmit">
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

      <div class="grid gap-4 sm:grid-cols-2">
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

        <div class="space-y-1.5">
          <label for="link-dlg-url" class="block text-[13px] font-medium text-[var(--ui-text)]">
            主链接 <span class="text-[var(--ui-danger)]">*</span>
          </label>
          <UiInput
            id="link-dlg-url"
            v-model="form.url"
            :maxlength="1024"
            :disabled="submitting"
            placeholder="https://example.com"
            @update:model-value="errors.url = ''"
          />
          <p v-if="errors.url" class="m-0 text-xs text-[var(--ui-danger)]">{{ errors.url }}</p>
        </div>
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
          :rows="3"
          :maxlength="500"
          :disabled="submitting"
          placeholder="可选，简短补充站点说明"
        />
      </div>

      <div class="grid gap-4 sm:grid-cols-2">
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">标签</label>
          <UiInput v-model="form.tags" :disabled="submitting" placeholder="例如：设计、文档、私有" />
        </div>
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">图标地址</label>
          <UiInput v-model="form.iconUrl" :disabled="submitting" placeholder="可选，填写 favicon 或图标地址" />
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
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="submitting" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="handleSubmit">保存</UiButton>
    </template>
  </UiDialog>
</template>
