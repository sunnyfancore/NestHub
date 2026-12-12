<script setup lang="ts">
import { Copy, Import, Pencil, Pin, Plus, RefreshCw, Search, Trash2 } from 'lucide-vue-next'
import { UiAlert, UiBadge, UiButton, UiEmpty, UiInput, UiPagination, UiSelect, UiSpinner } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { copyText } from '@/lib/utils'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getAdminCategories, getAdminLinks } from '@/api/admin'
import { createLink, deleteLink, updateLink } from '@/api/links'
import PortalLinkDialog from '@/components/portal/PortalLinkDialog.vue'
import type {
  AdminCategoryItem,
  AdminLinkItem,
  PortalCategoryOption,
  PortalLink,
  SavePortalLinkRequest,
} from '@/types/models'

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)

const loading = ref(false)
const saving = ref(false)
const keyword = ref('')
const categoryId = ref('')
const categories = ref<AdminCategoryItem[]>([])
const allLinks = ref<AdminLinkItem[]>([])
const dialogVisible = ref(false)
const editingLink = ref<PortalLink | null>(null)

const page = ref(1)
const pageSize = ref(20)

const categoryOptions = computed<PortalCategoryOption[]>(() =>
  categories.value.map((item) => ({
    id: item.id,
    parentId: item.parentId,
    name: item.parentName ? `${item.parentName} / ${item.name}` : item.name,
    level: item.parentId ? 2 : 1,
  })),
)

const filterOptions = computed(() => categoryOptions.value.map(({ id, name }) => ({ value: id, label: name })))
const pinnedOnly = ref(false)
const hasFilters = computed(() => !!keyword.value || !!categoryId.value || pinnedOnly.value)
const filteredLinks = computed(() => pinnedOnly.value ? allLinks.value.filter(link => link.isPinned) : allLinks.value)
const total = computed(() => filteredLinks.value.length)

const pagedLinks = computed(() => {
  const start = (page.value - 1) * pageSize.value
  return filteredLinks.value.slice(start, start + pageSize.value)
})

const categoriesError = ref('')
const linksError = ref('')
const categoriesReady = ref(false)
const categoriesLoading = ref(false)
let categoryRequestId = 0
async function loadCategories() {
  const requestId = ++categoryRequestId
  categoriesLoading.value = true
  categoriesError.value = ''
  try {
    const result = await getAdminCategories(targetTenantId.value)
    if (requestId !== categoryRequestId) return
    categories.value = result
    categoriesReady.value = true
  } catch (error: any) {
    if (requestId === categoryRequestId) categoriesError.value = error?.response?.data?.message || '分类读取失败，可重新加载；链接列表仍可查看。'
  } finally {
    if (requestId === categoryRequestId) categoriesLoading.value = false
  }
}

let linksRequestId = 0
let searchTimer: ReturnType<typeof setTimeout> | undefined
onBeforeUnmount(() => {
  clearTimeout(searchTimer)
  ++linksRequestId
  ++categoryRequestId
})

// 输入变化时立即作废旧查询，回车或切换分类时取消待执行的搜索。
watch(keyword, () => {
  ++linksRequestId
  clearTimeout(searchTimer)
  searchTimer = setTimeout(loadLinks, 300)
}, { flush: 'sync' })

async function loadLinks() {
  clearTimeout(searchTimer)
  const requestId = ++linksRequestId
  loading.value = true
  linksError.value = ''

  try {
    const result = await getAdminLinks({
      keyword: keyword.value || undefined,
      categoryId: categoryId.value || undefined,
      targetTenantId: targetTenantId.value,
    })
    if (requestId !== linksRequestId) return
    allLinks.value = result
    page.value = 1
  } catch (error: any) {
    if (requestId === linksRequestId) linksError.value = error?.response?.data?.message || '链接读取失败，请重新加载。'
  } finally {
    if (requestId === linksRequestId) loading.value = false
  }
}

function togglePinned() {
  pinnedOnly.value = !pinnedOnly.value
  page.value = 1
}

function resetFilters() {
  keyword.value = ''
  categoryId.value = ''
  pinnedOnly.value = false
  page.value = 1
  return loadLinks()
}

async function copyUrl(url: string) {
  if (await copyText(url)) toast.success('链接已复制。')
  else toast.warning('复制失败，请手动复制链接。')
}

function openCreate() {
  editingLink.value = null
  dialogVisible.value = true
}

function openEdit(item: AdminLinkItem) {
  editingLink.value = {
    id: item.id,
    categoryId: item.categoryId,
    categoryName: item.categoryName,
    title: item.title,
    url: item.url,
    standbyUrl: item.standbyUrl,
    description: item.description,
    tags: item.tags,
    iconUrl: item.iconUrl,
    fontIcon: item.fontIcon ?? '',
    isPinned: item.isPinned,
    sortOrder: item.sortOrder,
    clickCount: item.clickCount,
    checkStatus: 0,
    lastCheckedAt: null,
    lastVisitedAt: null,
  }
  dialogVisible.value = true
}

async function submit(payload: SavePortalLinkRequest) {
  if (saving.value || !categoriesReady.value) return
  saving.value = true

  try {
    if (editingLink.value) {
      await updateLink(editingLink.value.id, payload, targetTenantId.value)
      toast.success('链接已更新。')
    } else {
      await createLink(payload, targetTenantId.value)
      toast.success('链接已创建。')
    }

    dialogVisible.value = false
    await loadLinks()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '链接保存失败。')
  } finally {
    saving.value = false
  }
}

async function remove(item: AdminLinkItem) {
  const tenantId = targetTenantId.value
  const confirmed = await confirmDialog({
    title: '删除链接', message: `确认删除链接「${item.title}」吗？`, confirmText: '删除', variant: 'danger',
  })
  if (!confirmed || tenantId !== targetTenantId.value) return

  try {
    await deleteLink(item.id, targetTenantId.value)
    toast.success('链接已删除。')
    await loadLinks()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '链接删除失败。')
  }
}

watch(() => route.path, async () => {
  dialogVisible.value = false
  categoriesReady.value = false
  categories.value = []
  allLinks.value = []
  await Promise.all([loadCategories(), resetFilters()])
})

onMounted(async () => {
  await Promise.all([loadCategories(), loadLinks()])
})
</script>

<template>
  <div class="min-w-0 space-y-5 text-[var(--ui-text)]">
    <header class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="flex min-w-0 items-center gap-3">
        <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">{{ targetTenantId ? '公共链接' : '我的链接' }}</h1>
        <UiBadge class="tabular-nums">{{ total }} 条</UiBadge>
      </div>
      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <UiButton variant="primary" class="col-span-2 h-10 sm:h-9" :disabled="!categoriesReady || saving" @click="openCreate"><Plus class="size-4" />添加链接</UiButton>
        <UiButton class="h-10 sm:h-9" @click="$router.push('/admin/import')"><Import class="size-4" />书签导入</UiButton>
        <UiButton class="h-10 sm:h-9" :loading="loading" @click="loadLinks"><RefreshCw v-if="!loading" class="size-4" />刷新</UiButton>
      </div>
    </header>
    <UiAlert v-if="categoriesError" variant="warning" :title="categoriesError">
      <template #action><UiButton size="sm" :loading="categoriesLoading" @click="loadCategories">重新加载</UiButton></template>
    </UiAlert>
    <UiAlert v-if="linksError" variant="warning" :title="linksError">
      <template #action><UiButton size="sm" :loading="loading" @click="loadLinks">重新加载</UiButton></template>
    </UiAlert>
    <section class="min-w-0 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs">
      <div class="flex flex-col gap-2 border-b border-[var(--ui-border)] p-3 sm:flex-row sm:flex-wrap sm:items-center sm:p-4">
        <UiInput v-model="keyword" clearable aria-label="搜索标题或链接" placeholder="搜索标题或链接" class="h-10 sm:h-9 sm:max-w-xs" @enter="!$event.isComposing && loadLinks()" @clear="loadLinks">
          <template #prefix><Search class="size-4" /></template>
        </UiInput>
        <UiSelect v-model="categoryId" clearable :options="filterOptions" :disabled="!categoriesReady" placeholder="筛选分类" class="sm:w-52 [&_[role=combobox]]:h-10 sm:[&_[role=combobox]]:h-9" @change="loadLinks" />
        <div class="flex items-center gap-2">
          <UiButton size="sm" class="h-10 flex-1 rounded-full sm:h-8 sm:flex-none" :variant="pinnedOnly ? 'primary' : 'outline'" :aria-pressed="pinnedOnly" @click="togglePinned"><Pin class="size-3.5" />仅看置顶</UiButton>
          <UiButton v-if="hasFilters" size="sm" variant="ghost" class="h-10 flex-1 sm:h-8 sm:flex-none" @click="resetFilters">重置筛选</UiButton>
        </div>
      </div>
      <div class="relative min-h-24">
        <UiSpinner v-if="loading" overlay label="加载链接中" />
        <div v-if="pagedLinks.length" class="hidden max-h-[65vh] overflow-x-auto md:block">
          <table class="w-full text-left text-sm whitespace-nowrap tabular-nums">
            <thead class="sticky top-0 z-10 bg-[var(--ui-subtle)]/70 text-xs text-[var(--ui-text-muted)] backdrop-blur-md [&_th]:px-4 [&_th]:py-3 [&_th]:font-medium">
              <tr>
                <th scope="col">标题</th>
                <th scope="col">分类</th>
                <th scope="col">主链接</th>
                <th scope="col">点击数</th>
                <th scope="col" class="hidden xl:table-cell">排序值</th>
                <th scope="col" class="hidden xl:table-cell">更新时间</th>
                <th scope="col">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-[var(--ui-border)] [&_td]:px-4 [&_td]:py-3">
              <tr v-for="row in pagedLinks" :key="row.id" class="transition-colors hover:bg-[var(--ui-hover)]">
                <td class="max-w-60">
                  <div class="flex items-center gap-2">
                    <span class="truncate font-medium" :title="row.title">{{ row.title }}</span>
                    <UiBadge v-if="row.isPinned" variant="warning">置顶</UiBadge>
                  </div>
                </td>
                <td class="max-w-44"><UiBadge variant="outline" class="max-w-full"><span class="truncate" :title="row.categoryName || '未分类'">{{ row.categoryName || '未分类' }}</span></UiBadge></td>
                <td class="max-w-64"><a :href="row.url" target="_blank" rel="noopener noreferrer" :title="row.url" class="block truncate text-[var(--ui-accent)] hover:underline">{{ row.url }}</a></td>
                <td>{{ row.clickCount }}</td>
                <td class="hidden xl:table-cell">{{ row.sortOrder }}</td>
                <td class="hidden text-xs text-[var(--ui-text-muted)] xl:table-cell">{{ new Date(row.updatedAt).toLocaleString() }}</td>
                <td>
                  <div class="flex">
                    <UiButton size="icon" variant="ghost" aria-label="复制链接" title="复制链接" @click="copyUrl(row.url)"><Copy class="size-4" /></UiButton>
                    <UiButton size="icon" variant="ghost" aria-label="编辑链接" title="编辑链接" :disabled="!categoriesReady" @click="openEdit(row)"><Pencil class="size-4" /></UiButton>
                    <UiButton size="icon" variant="ghost" class="text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)]" aria-label="删除链接" title="删除链接" @click="remove(row)"><Trash2 class="size-4" /></UiButton>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="pagedLinks.length" class="grid grid-cols-1 gap-3 p-3 sm:grid-cols-2 md:hidden">
          <article v-for="row in pagedLinks" :key="row.id" class="min-w-0 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-surface)] text-sm tabular-nums">
            <div class="min-w-0 space-y-2 p-3">
              <div class="flex min-w-0 items-start gap-2">
                <span class="min-w-0 flex-1 truncate font-medium" :title="row.title">{{ row.title }}</span>
                <UiBadge v-if="row.isPinned" variant="warning" class="shrink-0">置顶</UiBadge>
              </div>
              <a :href="row.url" target="_blank" rel="noopener noreferrer" :title="row.url" class="block truncate text-[13px] text-[var(--ui-accent)] hover:underline">{{ row.url }}</a>
              <div class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5 text-xs text-[var(--ui-text-muted)]">
                <UiBadge variant="outline" class="max-w-full"><span class="truncate" :title="row.categoryName || '未分类'">{{ row.categoryName || '未分类' }}</span></UiBadge>
                <span>点击 {{ row.clickCount }}</span>
                <span>排序 {{ row.sortOrder }}</span>
                <span>更新于 {{ new Date(row.updatedAt).toLocaleString() }}</span>
              </div>
            </div>
            <div class="grid grid-cols-3 gap-2 border-t border-[var(--ui-border)] p-2">
              <UiButton size="sm" variant="ghost" class="h-10" @click="copyUrl(row.url)"><Copy class="size-4" />复制</UiButton>
              <UiButton size="sm" variant="ghost" class="h-10" :disabled="!categoriesReady" @click="openEdit(row)"><Pencil class="size-4" />编辑</UiButton>
              <UiButton size="sm" variant="ghost" class="h-10 text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)]" @click="remove(row)"><Trash2 class="size-4" />删除</UiButton>
            </div>
          </article>
        </div>
        <UiEmpty v-if="!loading && !linksError && !total" :title="hasFilters ? '没有符合筛选条件的链接' : '暂无链接'">
          <template #action>
            <UiButton v-if="hasFilters" variant="primary" @click="resetFilters">清除筛选</UiButton>
            <UiButton v-else variant="primary" :disabled="!categoriesReady || saving" @click="openCreate"><Plus class="size-4" />添加链接</UiButton>
          </template>
        </UiEmpty>
      </div>
      <footer class="overflow-x-auto border-t border-[var(--ui-border)] px-3 py-3 sm:px-4">
        <UiPagination v-model:page="page" v-model:page-size="pageSize" :total="total" />
      </footer>
    </section>

    <PortalLinkDialog
      v-model="dialogVisible"
      :link="editingLink"
      :category-options="categoryOptions"
      :submitting="saving"
      @submit="submit"
    />
  </div>
</template>
