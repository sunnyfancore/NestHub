<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Search, X } from 'lucide-vue-next'
import { UiButton, UiCheckbox, UiDialog, UiInput, UiSelect, UiTextarea } from '@/components/ui'
import { ensureFontAwesome, normalizeFaClass } from '@/composables/useFontAwesome'
import type { PortalCategory, PortalCategoryOption, SavePortalCategoryRequest } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  category?: PortalCategory | null
  parentOptions: PortalCategoryOption[]
  defaultParentId?: string | null
  submitting?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  submit: [payload: SavePortalCategoryRequest]
}>()

const form = ref<SavePortalCategoryRequest>({
  name: '',
  description: '',
  icon: '',
  parentId: undefined,
  sortOrder: 100,
  isPrivate: false,
})

const nameError = ref('')
const iconPickerVisible = ref(false)
const iconSearch = ref('')
const iconPicker = ref<HTMLElement>()
const iconTrigger = ref<HTMLButtonElement>()
const parentLocked = computed(() => Boolean(props.category?.children.length))

// 在对话框监听 Escape 之前收起图标选择器，下一次 Escape 才交给对话框。
watch(iconPickerVisible, (visible, _, onCleanup) => {
  if (!visible) return
  function onKeydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.isComposing) return
    event.preventDefault()
    event.stopPropagation()
    iconPickerVisible.value = false
    iconTrigger.value?.focus()
  }
  function onOutside(event: PointerEvent) {
    if (!iconPicker.value?.contains(event.target as Node)) iconPickerVisible.value = false
  }
  window.addEventListener('keydown', onKeydown, true)
  window.addEventListener('pointerdown', onOutside, true)
  onCleanup(() => {
    window.removeEventListener('keydown', onKeydown, true)
    window.removeEventListener('pointerdown', onOutside, true)
  })
})

const iconGroups = [
  { label: '常用', icons: ['fa-star', 'fa-heart', 'fa-home', 'fa-bookmark', 'fa-folder', 'fa-folder-open', 'fa-tag', 'fa-flag', 'fa-bolt', 'fa-fire', 'fa-gift', 'fa-trophy', 'fa-thumbs-up', 'fa-bell', 'fa-cog', 'fa-wrench', 'fa-search', 'fa-globe', 'fa-link', 'fa-external-link'] },
  { label: '技术', icons: ['fa-code', 'fa-terminal', 'fa-database', 'fa-server', 'fa-cloud', 'fa-desktop', 'fa-laptop', 'fa-mobile', 'fa-cube', 'fa-cubes', 'fa-git', 'fa-github', 'fa-linux', 'fa-windows', 'fa-android', 'fa-html5', 'fa-css3', 'fa-jsfiddle'] },
  { label: '工具', icons: ['fa-wrench', 'fa-key', 'fa-lock', 'fa-unlock', 'fa-shield', 'fa-book', 'fa-pencil', 'fa-paint-brush', 'fa-camera', 'fa-image', 'fa-file', 'fa-file-text', 'fa-download', 'fa-upload', 'fa-print', 'fa-copy', 'fa-paste', 'fa-trash', 'fa-archive'] },
  { label: '箭头/方向', icons: ['fa-arrow-up', 'fa-arrow-down', 'fa-arrow-left', 'fa-arrow-right', 'fa-angle-up', 'fa-angle-down', 'fa-angle-left', 'fa-angle-right', 'fa-chevron-up', 'fa-chevron-down', 'fa-chevron-left', 'fa-chevron-right', 'fa-exchange', 'fa-refresh', 'fa-repeat', 'fa-expand', 'fa-compress'] },
  { label: '商业', icons: ['fa-briefcase', 'fa-building', 'fa-users', 'fa-user', 'fa-envelope', 'fa-phone', 'fa-bar-chart', 'fa-line-chart', 'fa-pie-chart', 'fa-dollar', 'fa-shopping-cart', 'fa-credit-card', 'fa-money', 'fa-calculator', 'fa-calendar', 'fa-clock-o', 'fa-tasks'] },
  { label: '媒体', icons: ['fa-play', 'fa-pause', 'fa-stop', 'fa-music', 'fa-film', 'fa-video-camera', 'fa-headphones', 'fa-microphone', 'fa-youtube', 'fa-youtube-play', 'fa-spotify', 'fa-soundcloud'] },
  { label: '交通/位置', icons: ['fa-map', 'fa-map-marker', 'fa-map-pin', 'fa-location-arrow', 'fa-car', 'fa-plane', 'fa-ship', 'fa-train', 'fa-bicycle', 'fa-bus', 'fa-compass', 'fa-anchor'] },
  { label: '其他', icons: ['fa-magic', 'fa-coffee', 'fa-gamepad', 'fa-puzzle-piece', 'fa-lightbulb-o', 'fa-rocket', 'fa-space-shuttle', 'fa-eye', 'fa-eye-slash', 'fa-bug', 'fa-sitemap', 'fa-columns', 'fa-table', 'fa-list', 'fa-th', 'fa-th-large', 'fa-filter', 'fa-sort', 'fa-ellipsis-h', 'fa-circle', 'fa-square'] },
]

const filteredGroups = computed(() => {
  const keyword = iconSearch.value.trim().toLowerCase()
  if (!keyword) return iconGroups
  return iconGroups
    .map((group) => ({
      ...group,
      icons: group.icons.filter((ic) => ic.replace('fa-', '').includes(keyword)),
    }))
    .filter((group) => group.icons.length > 0)
})

const parentSelectOptions = computed(() =>
  props.parentOptions
    .filter((opt) => !props.category || opt.id !== props.category.id)
    .map((opt) => ({ label: opt.name, value: opt.id })),
)

function selectIcon(icon: string) {
  form.value.icon = icon
  iconPickerVisible.value = false
  iconSearch.value = ''
}

function clearIcon() {
  form.value.icon = ''
}

watch(
  () => [props.modelValue, props.category, props.defaultParentId],
  () => {
    if (!props.modelValue) return
    void ensureFontAwesome().catch(() => {})
    iconPickerVisible.value = false
    iconSearch.value = ''
    nameError.value = ''
    form.value = props.category
      ? {
          name: props.category.name,
          description: props.category.description || '',
          icon: props.category.icon || '',
          parentId: props.category.parentId || undefined,
          sortOrder: props.category.sortOrder,
          isPrivate: Boolean(props.category.isPrivate),
        }
      : {
          name: '',
          description: '',
          icon: '',
          parentId: props.defaultParentId || undefined,
          sortOrder: 100,
          isPrivate: false,
        }
  },
  { immediate: true },
)

function handleSubmit() {
  if (props.submitting) return
  if (!form.value.name.trim()) {
    nameError.value = '请输入分类名称。'
    return
  }
  nameError.value = ''
  const sortOrder = Number(form.value.sortOrder)
  emit('submit', {
    ...form.value,
    name: form.value.name.trim(),
    description: form.value.description?.trim() || '',
    icon: form.value.icon?.trim() || '',
    parentId: parentLocked.value ? undefined : form.value.parentId || undefined,
    sortOrder: Number.isFinite(sortOrder) ? Math.max(0, Math.min(9999, Math.round(sortOrder))) : 100,
  })
}
</script>

<template>
  <UiDialog
    :open="modelValue"
    :title="category ? '编辑分类' : '新建分类'"
    max-width="560px"
    :close-on-backdrop="false"
    :close-on-escape="!iconPickerVisible"
    :prevent-close="Boolean(submitting)"
    @update:open="emit('update:modelValue', $event)"
  >
    <form class="space-y-4" @submit.prevent="handleSubmit">
      <div class="space-y-1.5">
        <div class="flex items-center justify-between">
          <label for="cat-dlg-name" class="text-[13px] font-medium text-[var(--ui-text)]">
            分类名称 <span class="text-[var(--ui-danger)]">*</span>
          </label>
          <span class="text-[11px] tabular-nums text-[var(--ui-text-subtle)]">{{ form.name.length }}/80</span>
        </div>
        <UiInput
          id="cat-dlg-name"
          v-model="form.name"
          :maxlength="80"
          :disabled="submitting"
          placeholder="例如：常用工具、开发文档"
          @update:model-value="nameError = ''"
        />
        <p v-if="nameError" class="m-0 text-xs text-[var(--ui-danger)]">{{ nameError }}</p>
      </div>

      <div class="grid gap-4 sm:grid-cols-2">
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">父级分类</label>
          <UiSelect
            :model-value="form.parentId ?? ''"
            :options="parentSelectOptions"
            clearable
            :disabled="submitting || parentLocked"
            placeholder="顶级分类"
            @update:model-value="form.parentId = $event || undefined"
          />
          <p v-if="parentLocked" class="m-0 text-xs text-[var(--ui-text-muted)]">包含子分类的一级分类不可降级为二级分类</p>
        </div>

        <div ref="iconPicker" class="relative space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">图标</label>
          <div class="flex items-center gap-1.5">
            <button
              type="button"
              :disabled="submitting"
              ref="iconTrigger"
              aria-label="选择分类图标"
              :aria-expanded="iconPickerVisible"
              class="flex h-9 flex-1 items-center justify-center gap-2 rounded-lg border border-[var(--ui-border)] bg-[var(--ui-bg)] px-3 text-sm transition-colors hover:border-[var(--ui-border-strong)] cursor-pointer disabled:opacity-55"
              @click="iconPickerVisible = !iconPickerVisible"
            >
              <template v-if="form.icon">
                <i :class="[normalizeFaClass(form.icon), 'text-[var(--ui-accent-ink)] text-base']" aria-hidden="true" />
                <span class="text-xs text-[var(--ui-text-muted)]">{{ form.icon }}</span>
              </template>
              <span v-else class="text-[var(--ui-text-subtle)]">选择图标</span>
            </button>
            <button
              v-if="form.icon"
              type="button"
              :disabled="submitting"
              aria-label="清除分类图标"
              class="inline-flex size-9 shrink-0 items-center justify-center rounded-lg border border-[var(--ui-border)] text-[var(--ui-text-subtle)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)] cursor-pointer"
              @click="clearIcon"
            >
              <X class="size-4" />
            </button>
          </div>

          <div
            v-if="iconPickerVisible"
            class="absolute left-0 right-0 top-full z-30 mt-1.5 max-h-72 overflow-y-auto rounded-xl border border-[var(--ui-border)] bg-[var(--ui-bg)] p-3 shadow-xl"
          >
            <UiInput v-model="iconSearch" size="sm" placeholder="搜索图标..." aria-label="搜索分类图标" class="mb-2.5">
              <template #prefix><Search class="size-3.5" /></template>
            </UiInput>
            <p v-if="!filteredGroups.length" class="m-0 py-4 text-center text-xs text-[var(--ui-text-subtle)]">
              没有匹配的图标，试试其他关键词。
            </p>
            <div class="space-y-3">
              <div v-for="group in filteredGroups" :key="group.label">
                <div class="mb-1 text-[11px] font-semibold text-[var(--ui-text-subtle)]">{{ group.label }}</div>
                <div class="flex flex-wrap gap-1">
                  <button
                    v-for="icon in group.icons"
                    :key="icon"
                    type="button"
                    :disabled="submitting"
                    :title="icon"
                    :aria-label="icon"
                    :aria-pressed="form.icon === icon"
                    class="inline-flex size-8 items-center justify-center rounded-md border text-sm transition-colors cursor-pointer"
                    :class="
                      form.icon === icon
                        ? 'border-[var(--ui-accent)] bg-[var(--ui-accent)] text-[var(--ui-accent-fg)]'
                        : 'border-transparent text-[var(--ui-text-muted)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-accent-ink)]'
                    "
                    @click="selectIcon(icon)"
                  >
                    <i :class="['fa', icon]" aria-hidden="true" />
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div class="space-y-1.5">
        <div class="flex items-center justify-between">
          <label for="cat-dlg-desc" class="text-[13px] font-medium text-[var(--ui-text)]">分类描述</label>
          <span class="text-[11px] tabular-nums text-[var(--ui-text-subtle)]">{{ (form.description || '').length }}/255</span>
        </div>
        <UiTextarea
          id="cat-dlg-desc"
          v-model="form.description"
          :rows="3"
          :maxlength="255"
          :disabled="submitting"
          placeholder="可选，简短描述分类用途"
        />
      </div>

      <div class="grid gap-4 sm:grid-cols-[160px_1fr] sm:items-end">
        <div class="space-y-1.5">
          <label for="cat-dlg-sort" class="block text-[13px] font-medium text-[var(--ui-text)]">排序值</label>
          <UiInput
            id="cat-dlg-sort"
            :model-value="form.sortOrder"
            type="number"
            :min="0"
            :max="9999"
            :disabled="submitting"
            @update:model-value="form.sortOrder = Number($event)"
          />
        </div>
        <div class="flex min-h-9 items-center rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2">
          <UiCheckbox v-model="form.isPrivate" :disabled="submitting">
            <span class="text-xs font-medium text-[var(--ui-text)]">私密分类</span>
            <span class="ml-1 text-xs text-[var(--ui-text-muted)]">（首页默认隐藏，需解锁查看）</span>
          </UiCheckbox>
        </div>
      </div>
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="submitting" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="handleSubmit">保存</UiButton>
    </template>
  </UiDialog>
</template>
