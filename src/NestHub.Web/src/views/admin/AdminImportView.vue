<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowRight, CircleCheck, CircleX, FileText, Layers, Upload, X } from 'lucide-vue-next'
import { getAdminCategories, importBookmarks } from '@/api/admin'
import { UiAlert, UiBadge, UiButton, UiCheckbox, UiSelect } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { cn } from '@/lib/utils'
import { notifyPortalDataChanged } from '@/lib/portalEvents'
import type { AdminCategoryItem, BookmarkImportResult } from '@/types/models'

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)

const loading = ref(false)
const categoryId = ref('')
const skipDuplicates = ref(true)
const categories = ref<AdminCategoryItem[]>([])
const file = ref<File | null>(null)
const result = ref<BookmarkImportResult | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)
const dragDepth = ref(0)
const dragActive = computed(() => dragDepth.value > 0)

const categoryOptions = computed(() => categories.value.map(item => ({
  label: item.parentName ? `${item.parentName} / ${item.name}` : item.name,
  value: item.id,
})))

async function loadCategories() {
  const tenant = targetTenantId.value
  try {
    const list = await getAdminCategories(tenant)
    if (tenant !== targetTenantId.value) return
    categories.value = list
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取分类列表失败。')
  }
}

function isBookmarkFile(candidate: File) {
  return /\.html?$/i.test(candidate.name)
}

/** 统一处理选择与拖入的文件，只接受 .html / .htm。 */
function acceptFile(candidate: File | undefined | null) {
  if (!candidate || loading.value) return
  if (!isBookmarkFile(candidate)) {
    toast.warning('仅支持 .html / .htm 格式的书签文件。')
    return
  }
  file.value = candidate
  result.value = null
}

function openPicker() {
  if (loading.value) return
  fileInputRef.value?.click()
}

function handleInputChange(event: Event) {
  const input = event.target as HTMLInputElement
  acceptFile(input.files?.[0])
  input.value = ''
}

function handleDragEnter(event: DragEvent) {
  if (loading.value || !event.dataTransfer?.types.includes('Files')) return
  dragDepth.value++
}

function handleDragLeave() {
  dragDepth.value = Math.max(0, dragDepth.value - 1)
}

function handleDrop(event: DragEvent) {
  dragDepth.value = 0
  acceptFile(event.dataTransfer?.files?.[0])
}

function clearFile() {
  if (loading.value) return
  file.value = null
  result.value = null
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`
}

async function submit() {
  if (loading.value) return
  if (!file.value) {
    toast.warning('请选择书签 HTML 文件。')
    return
  }

  loading.value = true

  try {
    const imported = await importBookmarks(categoryId.value || undefined, file.value, skipDuplicates.value, targetTenantId.value)
    result.value = imported
    if (imported.imported > 0) notifyPortalDataChanged()
    if (imported.imported === 0 && imported.failed > 0) toast.error('书签导入失败，没有书签被成功导入。')
    else if (imported.failed > 0) toast.warning(`已导入 ${imported.imported} 个书签，${imported.failed} 个导入失败。`)
    else if (imported.imported === 0) toast.warning('未在文件中发现可导入的书签。')
    else toast.success(targetTenantId.value ? '公共空间书签导入完成。' : '书签导入完成。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '书签导入失败。')
  } finally {
    loading.value = false
  }
}

watch(targetTenantId, () => {
  categoryId.value = ''
  file.value = null
  result.value = null
  categories.value = []
  void loadCategories()
}, { immediate: true })

const labelClass = 'text-[13px] font-medium text-[var(--ui-text)]'
const hintClass = 'text-xs leading-relaxed text-[var(--ui-text-subtle)]'
</script>

<template>
  <div class="mx-auto grid w-full max-w-4xl gap-5">
    <header class="min-w-0">
      <div class="flex flex-wrap items-center gap-2">
        <h1 class="text-xl font-semibold tracking-tight text-[var(--ui-text)] sm:text-2xl">{{ targetTenantId ? '公共书签导入' : '书签导入' }}</h1>
        <UiBadge v-if="targetTenantId" variant="accent">公共空间</UiBadge>
      </div>
      <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">支持导入浏览器导出的 HTML 书签文件。不选分类时，将自动根据书签文件中的文件夹结构创建分类。</p>
    </header>

    <form
      class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] shadow-[0_1px_2px_rgba(17,32,30,0.04)]"
      @submit.prevent="submit"
    >
      <div class="grid gap-6 p-4 sm:p-6">
        <!-- Dropzone -->
        <div class="grid gap-1.5">
          <span :class="labelClass">书签文件</span>
          <input
            ref="fileInputRef"
            type="file"
            accept=".html,.htm"
            class="sr-only"
            tabindex="-1"
            aria-hidden="true"
            @change="handleInputChange"
          />
          <div
            :class="cn(
              'relative rounded-xl border-2 border-dashed transition-colors duration-150',
              dragActive
                ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]'
                : file
                  ? 'border-[var(--ui-border)] bg-[var(--ui-subtle)]'
                  : 'border-[var(--ui-border-strong)] bg-[var(--ui-subtle)] hover:border-[var(--ui-accent)] hover:bg-[color-mix(in_srgb,var(--ui-accent-soft)_60%,var(--ui-subtle))]',
            )"
            @dragenter.prevent="handleDragEnter"
            :aria-busy="loading"
            @dragover.prevent
            @dragleave.prevent="handleDragLeave"
            @drop.prevent="handleDrop"
          >
            <button
              v-if="!file"
              type="button"
              class="flex w-full cursor-pointer flex-col items-center justify-center gap-3 rounded-[10px] px-4 py-8 text-center sm:px-6 sm:py-10 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]"
              @click="openPicker"
            >
              <span
                :class="cn(
                  'grid size-12 place-items-center rounded-2xl border bg-[var(--ui-bg)] shadow-xs transition-all duration-150',
                  dragActive ? 'scale-105 border-[var(--ui-accent)] text-[var(--ui-accent)]' : 'border-[var(--ui-border)] text-[var(--ui-text-muted)]',
                )"
              >
                <Upload class="size-5" aria-hidden="true" />
              </span>
              <span>
                <!-- 触屏设备无法拖拽文件，手机端直接提示点击选择。 -->
                <span class="block text-sm font-medium text-[var(--ui-text)] sm:hidden">点击选择 HTML 书签文件</span>
                <span class="hidden text-sm font-medium text-[var(--ui-text)] sm:block">
                  {{ dragActive ? '松开鼠标以添加文件' : '将 HTML 书签文件拖到这里' }}
                </span>
                <span class="mt-1 block text-xs text-[var(--ui-text-subtle)]">
                  <span class="hidden sm:inline">或 <span class="font-medium text-[var(--ui-accent)] underline-offset-2 hover:underline">点击选择文件</span> · </span>支持 .html / .htm
                </span>
              </span>
            </button>

            <div v-else class="flex min-w-0 items-center gap-2 p-3 sm:gap-3 sm:p-4">
              <span class="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]">
                <FileText class="size-5" aria-hidden="true" />
              </span>
              <div class="min-w-0 flex-1">
                <p class="truncate text-sm font-medium text-[var(--ui-text)]" :title="file.name">{{ file.name }}</p>
                <p class="text-xs tabular-nums text-[var(--ui-text-subtle)]">{{ formatSize(file.size) }} · 拖入新文件可替换</p>
              </div>
              <UiButton variant="ghost" size="sm" class="h-10 shrink-0 sm:h-8" :disabled="loading" @click="openPicker">更换</UiButton>
              <UiButton variant="ghost" size="icon" class="size-10 shrink-0 sm:size-8" aria-label="移除文件" :disabled="loading" @click="clearFile">
                <X class="size-4" aria-hidden="true" />
              </UiButton>
            </div>
          </div>
        </div>

        <!-- Target category -->
        <div class="grid gap-1.5 sm:max-w-sm">
          <span :class="labelClass">目标分类（可选）</span>
          <UiSelect
            v-model="categoryId"
            :options="categoryOptions"
            clearable
            :disabled="loading"
            placeholder="不选则自动创建分类"
            aria-label="目标分类"
            class="[&_[role=combobox]]:h-10 sm:[&_[role=combobox]]:h-9"
          />
          <p :class="hintClass">不选择时，将按书签文件中的文件夹结构自动创建分类。</p>
        </div>

        <div class="grid gap-1">
          <UiCheckbox v-model="skipDuplicates" :disabled="loading" label="自动跳过已有重复链接" />
          <p :class="hintClass" class="pl-6.5">与已有链接地址相同的书签将被跳过，不会重复导入。</p>
        </div>
      </div>

      <div class="flex flex-col gap-2.5 rounded-b-2xl border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between sm:gap-3 sm:px-6">
        <p :class="hintClass">{{ file ? '准备就绪，点击开始导入。' : '请先选择书签文件。' }}</p>
        <UiButton type="submit" variant="primary" class="h-10 w-full sm:h-9 sm:w-auto" :loading="loading" :disabled="!file">
          <Upload v-if="!loading" class="size-4" aria-hidden="true" />开始导入
        </UiButton>
      </div>
    </form>

    <!-- Result -->
    <section v-if="result" aria-labelledby="import-result-title" class="grid gap-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 id="import-result-title" class="text-base font-semibold text-[var(--ui-text)]">导入结果</h2>
        <RouterLink to="/admin/links" custom v-slot="{ navigate }">
          <UiButton variant="outline" size="sm" class="h-10 sm:h-8" @click="navigate">
            查看我的链接<ArrowRight class="size-3.5" aria-hidden="true" />
          </UiButton>
        </RouterLink>
      </div>
      <div class="grid grid-cols-3 gap-2 sm:gap-4">
        <div class="min-w-0 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-3 sm:p-5">
          <div class="flex items-center gap-2 text-xs font-medium text-[var(--ui-text-muted)]">
            <Layers class="size-3.5 shrink-0" aria-hidden="true" /><span class="truncate">总数</span>
          </div>
          <div class="mt-2 text-2xl font-semibold tabular-nums text-[var(--ui-text)] sm:text-[28px]">{{ result.total }}</div>
        </div>
        <div class="min-w-0 rounded-2xl border border-[color-mix(in_srgb,var(--ui-success)_25%,var(--ui-border))] bg-[var(--ui-success-soft)] p-3 sm:p-5">
          <div class="flex items-center gap-2 text-xs font-medium text-[var(--ui-success)]">
            <CircleCheck class="size-3.5 shrink-0" aria-hidden="true" /><span class="truncate">成功导入</span>
          </div>
          <div class="mt-2 text-2xl font-semibold tabular-nums text-[var(--ui-success)] sm:text-[28px]">{{ result.imported }}</div>
        </div>
        <div
          :class="cn(
            'min-w-0 rounded-2xl border p-3 sm:p-5',
            result.failed > 0
              ? 'border-[color-mix(in_srgb,var(--ui-danger)_25%,var(--ui-border))] bg-[var(--ui-danger-soft)]'
              : 'border-[var(--ui-border)] bg-[var(--ui-surface)]',
          )"
        >
          <div :class="cn('flex items-center gap-2 text-xs font-medium', result.failed > 0 ? 'text-[var(--ui-danger)]' : 'text-[var(--ui-text-muted)]')">
            <CircleX class="size-3.5 shrink-0" aria-hidden="true" /><span class="truncate">失败</span>
          </div>
          <div :class="cn('mt-2 text-2xl font-semibold tabular-nums sm:text-[28px]', result.failed > 0 ? 'text-[var(--ui-danger)]' : 'text-[var(--ui-text)]')">
            {{ result.failed }}
          </div>
        </div>
      </div>
      <UiAlert
        v-if="result.failed > 0"
        :variant="result.imported === 0 ? 'danger' : 'warning'"
        :description="result.imported === 0 ? '所有书签均导入失败，请检查书签文件内容后重试。' : '部分书签导入失败，请检查书签文件内容后重试。'"
      />
    </section>

  </div>
</template>
