<script setup lang="ts">
import { Activity, Copy, FolderInput, ImageOff, Import, Layers, Pencil, Pin, PinOff, Plus, RefreshCw, Search, Tag, Trash2, TriangleAlert, Wand2, X } from 'lucide-vue-next'
import { UiAlert, UiBadge, UiButton, UiCheckbox, UiDialog, UiEmpty, UiInput, UiPagination, UiSelect, UiSpinner } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { copyText } from '@/lib/utils'
import { notifyPortalDataChanged } from '@/lib/portalEvents'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { batchLinks, getAdminCategories, getAdminLinks, getBrokenIcons, getDuplicateLinks, mergeDuplicateLinks, refreshBrokenIcons, runLinkHealthCheck } from '@/api/admin'
import { createLink, deleteLink, updateLink } from '@/api/links'
import PortalLinkDialog from '@/components/portal/PortalLinkDialog.vue'
import AdminAiOrganizeDialog from '@/components/admin/AdminAiOrganizeDialog.vue'
import type {
  AdminCategoryItem,
  AdminLinkItem,
  BrokenIconItem,
  BrokenIconReason,
  DuplicateGroup,
  LinkBatchAction,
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
const aiOrganizeVisible = ref(false)
const aiOrganizeScope = ref<'missing' | 'all' | 'selected'>('missing')

function openAiOrganize(initialScope: 'missing' | 'all' | 'selected' = 'missing') {
  aiOrganizeScope.value = initialScope
  aiOrganizeVisible.value = true
}

async function handleAiOrganizeApplied() {
  notifyPortalDataChanged()
  clearSelection()
  await Promise.all([loadCategories(), loadLinks()])
}

const page = ref(1)
const pageSize = ref(20)

const categoryOptions = computed<PortalCategoryOption[]>(() => {
  const privateParents = new Set(categories.value.filter(i => i.isPrivate).map(i => i.id))
  return categories.value.map((item) => ({
    id: item.id,
    parentId: item.parentId,
    name: item.parentName ? `${item.parentName} / ${item.name}` : item.name,
    level: item.parentId ? 2 : 1,
    isPrivate: Boolean(item.isPrivate || (item.parentId && privateParents.has(item.parentId))),
  }))
})

const filterOptions = computed(() => categoryOptions.value.map(({ id, name }) => ({ value: id, label: name })))
const pinnedOnly = ref(false)
const abnormalOnly = ref(false)
const hasFilters = computed(() => !!keyword.value || !!categoryId.value || pinnedOnly.value || abnormalOnly.value)
const filteredLinks = computed(() => allLinks.value.filter(link =>
  (!pinnedOnly.value || link.isPinned) && (!abnormalOnly.value || isAbnormal(link))))
const total = computed(() => filteredLinks.value.length)

const pagedLinks = computed(() => {
  const start = (page.value - 1) * pageSize.value
  return filteredLinks.value.slice(start, start + pageSize.value)
})

type BadgeVariant = 'default' | 'accent' | 'success' | 'warning' | 'danger' | 'outline'
const HEALTH_META: Record<number, { label: string; variant: BadgeVariant }> = {
  1: { label: '正常', variant: 'success' },
  2: { label: '跳转', variant: 'accent' },
  3: { label: '失效', variant: 'danger' },
  4: { label: '内网/超时', variant: 'warning' },
}

/** 失效或内网/超时视为异常链接。 */
function isAbnormal(link: AdminLinkItem) {
  return link.checkStatus === 3 || link.checkStatus === 4
}

function healthOf(link: AdminLinkItem) {
  return HEALTH_META[link.checkStatus ?? 0]
}

function healthTitle(link: AdminLinkItem) {
  const meta = healthOf(link)
  if (!meta) return ''
  return link.lastCheckedAt ? `${meta.label} · 检测于 ${new Date(link.lastCheckedAt).toLocaleString()}` : meta.label
}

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
    const alive = new Set(result.map(link => link.id))
    selectedIds.value = new Set([...selectedIds.value].filter(id => alive.has(id)))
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

function toggleAbnormal() {
  abnormalOnly.value = !abnormalOnly.value
  page.value = 1
}

// ── 健康巡检 ──
const checking = ref(false)
async function runHealthCheck(ids?: string[]) {
  if (checking.value) return
  const tenantId = targetTenantId.value
  checking.value = true
  try {
    const result = await runLinkHealthCheck(tenantId, ids)
    if (tenantId !== targetTenantId.value) return
    const summary = `巡检完成：共 ${result.checked} 条，正常 ${result.ok}，跳转 ${result.redirect}，失效 ${result.broken}，内网/超时 ${result.intranet}。`
    if (result.broken > 0) toast.warning(summary)
    else toast.success(summary)
    await loadLinks()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '链接巡检失败。')
  } finally {
    checking.value = false
  }
}

// ── 多选与批量操作 ──
const selectedIds = ref(new Set<string>())
const selectedCount = computed(() => selectedIds.value.size)
const pageAllSelected = computed(() => pagedLinks.value.length > 0 && pagedLinks.value.every(link => selectedIds.value.has(link.id)))
const batchBusy = ref(false)

function setSelected(id: string, checked: boolean) {
  const next = new Set(selectedIds.value)
  if (checked) next.add(id)
  else next.delete(id)
  selectedIds.value = next
}

function togglePageSelection(checked: boolean) {
  const next = new Set(selectedIds.value)
  for (const link of pagedLinks.value) {
    if (checked) next.add(link.id)
    else next.delete(link.id)
  }
  selectedIds.value = next
}

function selectAllFiltered() {
  selectedIds.value = new Set(filteredLinks.value.map(link => link.id))
}

function clearSelection() {
  selectedIds.value = new Set()
}

const ACTION_LABEL: Record<LinkBatchAction, string> = {
  move: '移动', pin: '置顶', unpin: '取消置顶', delete: '删除', addTag: '添加标签', removeTag: '移除标签',
}

/** 执行批量操作，成功后刷新列表并清空选择。 */
async function applyBatch(action: LinkBatchAction, extra: { categoryId?: string; tag?: string } = {}) {
  const ids = [...selectedIds.value]
  if (!ids.length || batchBusy.value) return false
  const tenantId = targetTenantId.value
  batchBusy.value = true
  try {
    const { affected } = await batchLinks({ ids, action, ...extra }, tenantId)
    if (tenantId !== targetTenantId.value) return false
    toast.success(`已${ACTION_LABEL[action]} ${affected} 条链接。`)
    notifyPortalDataChanged()
    clearSelection()
    await loadLinks()
    return true
  } catch (error: any) {
    toast.error(error?.response?.data?.message || `批量${ACTION_LABEL[action]}失败。`)
    return false
  } finally {
    batchBusy.value = false
  }
}

async function batchDelete() {
  const confirmed = await confirmDialog({
    title: '批量移入回收站', message: `确认将选中的 ${selectedCount.value} 条链接移入回收站吗？30 天内可在回收站恢复。`, confirmText: '移入回收站', variant: 'danger',
  })
  if (confirmed) await applyBatch('delete')
}

const batchDialog = ref<{ open: boolean; mode: 'move' | 'tag'; categoryId: string; tag: string; tagAction: string }>({
  open: false, mode: 'move', categoryId: '', tag: '', tagAction: 'addTag',
})
const tagActionOptions = [
  { value: 'addTag', label: '添加标签' },
  { value: 'removeTag', label: '移除标签' },
]

function openBatchDialog(mode: 'move' | 'tag') {
  batchDialog.value = { open: true, mode, categoryId: '', tag: '', tagAction: 'addTag' }
}

async function submitBatchDialog() {
  const state = batchDialog.value
  let done = false
  if (state.mode === 'move') {
    if (!state.categoryId) {
      toast.warning('请选择目标分类。')
      return
    }
    done = await applyBatch('move', { categoryId: state.categoryId })
  } else {
    const tag = state.tag.trim()
    if (!tag) {
      toast.warning('请输入标签。')
      return
    }
    done = await applyBatch(state.tagAction === 'removeTag' ? 'removeTag' : 'addTag', { tag })
  }
  if (done) batchDialog.value.open = false
}

// ── 重复链接检测 ──
const duplicateVisible = ref(false)
const duplicateLoading = ref(false)
const duplicateGroups = ref<DuplicateGroup[]>([])
const keepChoice = ref<Record<string, string>>({})
const mergingKey = ref('')

/** 默认保留置顶、点击数更高、更早创建（排在前面）的链接。 */
function defaultKeepId(group: DuplicateGroup) {
  return [...group.links].sort((a, b) => Number(b.isPinned) - Number(a.isPinned) || b.clickCount - a.clickCount)[0]?.id || ''
}

async function openDuplicates() {
  duplicateVisible.value = true
  duplicateLoading.value = true
  duplicateGroups.value = []
  const tenantId = targetTenantId.value
  try {
    const groups = (await getDuplicateLinks(tenantId)).filter(group => group.links.length > 1)
    if (tenantId !== targetTenantId.value) return
    duplicateGroups.value = groups
    keepChoice.value = Object.fromEntries(groups.map(group => [group.normalizedUrl, defaultKeepId(group)]))
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '重复链接检测失败。')
  } finally {
    duplicateLoading.value = false
  }
}

async function mergeGroups(groups: DuplicateGroup[]) {
  if (mergingKey.value || !groups.length) return
  const tenantId = targetTenantId.value
  mergingKey.value = groups.length === 1 ? groups[0].normalizedUrl : '*'
  let removed = 0
  const merged = new Set<string>()
  try {
    for (const group of groups) {
      const keepId = keepChoice.value[group.normalizedUrl] || defaultKeepId(group)
      const removeIds = group.links.map(link => link.id).filter(id => id !== keepId)
      if (!keepId || !removeIds.length) continue
      const result = await mergeDuplicateLinks(keepId, removeIds, tenantId)
      if (tenantId !== targetTenantId.value) return
      removed += result.removed
      merged.add(group.normalizedUrl)
    }
    toast.success(`已合并 ${merged.size} 组，移除 ${removed} 条重复链接。`)
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '合并重复链接失败。')
  } finally {
    duplicateGroups.value = duplicateGroups.value.filter(group => !merged.has(group.normalizedUrl))
    mergingKey.value = ''
    if (merged.size) {
      notifyPortalDataChanged()
      await loadLinks()
    }
  }
}

// ── 破图集中治理 ──
const brokenVisible = ref(false)
const brokenLoading = ref(false)
const brokenItems = ref<BrokenIconItem[]>([])
const refreshingIconId = ref('')
let brokenRequestSeq = 0

const BROKEN_REASON_META: Record<BrokenIconReason, { label: string; variant: BadgeVariant }> = {
  missing: { label: '无图标', variant: 'outline' },
  invalid: { label: '无效地址', variant: 'warning' },
  unreachable: { label: '图标不可达', variant: 'danger' },
}

function brokenReasonMeta(reason: BrokenIconReason) {
  return BROKEN_REASON_META[reason] ?? { label: reason, variant: 'outline' as BadgeVariant }
}

async function openBrokenIcons() {
  const seq = ++brokenRequestSeq
  brokenVisible.value = true
  brokenLoading.value = true
  brokenItems.value = []
  const tenantId = targetTenantId.value
  try {
    const items = await getBrokenIcons(tenantId)
    if (seq !== brokenRequestSeq || tenantId !== targetTenantId.value) return
    brokenItems.value = items
  } catch (error: any) {
    if (seq === brokenRequestSeq && tenantId === targetTenantId.value) {
      toast.error(error?.response?.data?.message || '检测异常图标失败。')
    }
  } finally {
    if (seq === brokenRequestSeq && tenantId === targetTenantId.value) brokenLoading.value = false
  }
}

async function handleRefreshIcons(ids?: string[]) {
  if (refreshingIconId.value) return
  const seq = ++brokenRequestSeq
  const tenantId = targetTenantId.value
  refreshingIconId.value = ids?.length === 1 ? ids[0]! : '*'
  const BATCH_SIZE = 60
  try {
    let checked = 0
    let updated = 0
    let failed = 0
    if (ids && ids.length > BATCH_SIZE) {
      for (let i = 0; i < ids.length; i += BATCH_SIZE) {
        const result = await refreshBrokenIcons(tenantId, ids.slice(i, i + BATCH_SIZE))
        if (seq !== brokenRequestSeq || tenantId !== targetTenantId.value) return
        checked += result.checked
        updated += result.updated
        failed += result.failed
      }
    } else {
      const result = await refreshBrokenIcons(tenantId, ids)
      if (seq !== brokenRequestSeq || tenantId !== targetTenantId.value) return
      checked = result.checked
      updated = result.updated
      failed = result.failed
    }
    const msg = `图标重抓完成：检测 ${checked} 条，更新 ${updated} 条，失败 ${failed} 条。`
    if (updated > 0) {
      toast.success(msg)
      notifyPortalDataChanged()
      await loadLinks()
      if (seq !== brokenRequestSeq || tenantId !== targetTenantId.value) return
    } else if (failed > 0) {
      toast.warning(msg)
    } else {
      toast.info(msg)
    }
    const refreshed = await getBrokenIcons(tenantId)
    if (seq !== brokenRequestSeq || tenantId !== targetTenantId.value) return
    brokenItems.value = refreshed
  } catch (error: any) {
    if (seq === brokenRequestSeq && tenantId === targetTenantId.value) {
      toast.error(error?.response?.data?.message || '批量重抓图标失败。')
    }
  } finally {
    if (seq === brokenRequestSeq) refreshingIconId.value = ''
  }
}

function resetFilters() {
  keyword.value = ''
  categoryId.value = ''
  pinnedOnly.value = false
  abnormalOnly.value = false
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
    checkStatus: item.checkStatus ?? 0,
    lastCheckedAt: item.lastCheckedAt ?? null,
    lastVisitedAt: null,
    monitorEnabled: Boolean(item.monitorEnabled),
    lastLatencyMs: item.lastLatencyMs ?? null,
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
    notifyPortalDataChanged()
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
    title: '移入回收站', message: `确认将链接「${item.title}」移入回收站吗？30 天内可在回收站恢复。`, confirmText: '移入回收站', variant: 'danger',
  })
  if (!confirmed || tenantId !== targetTenantId.value) return

  try {
    await deleteLink(item.id, targetTenantId.value)
    toast.success('链接已移入回收站。')
    notifyPortalDataChanged()
    await loadLinks()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '链接删除失败。')
  }
}

watch(() => route.path, async () => {
  ++brokenRequestSeq
  dialogVisible.value = false
  aiOrganizeVisible.value = false
  duplicateVisible.value = false
  brokenVisible.value = false
  refreshingIconId.value = ''
  brokenLoading.value = false
  batchDialog.value.open = false
  clearSelection()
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
      <div class="flex min-w-0 flex-wrap items-center gap-2.5">
        <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">{{ targetTenantId ? '公共链接' : '链接管理' }}</h1>
        <UiBadge v-if="targetTenantId" variant="accent">公共空间</UiBadge>
        <UiBadge class="tabular-nums">{{ total }} 条</UiBadge>
      </div>
      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <UiButton variant="primary" class="col-span-2 h-10 sm:h-9" :disabled="!categoriesReady || saving" @click="openCreate"><Plus class="size-4" />添加链接</UiButton>
        <UiButton variant="outline" class="h-10 sm:h-9" :disabled="!categoriesReady" @click="openAiOrganize(allLinks.length ? 'missing' : 'all')"><Wand2 class="size-4 text-[var(--ui-accent)]" />AI 智能整理</UiButton>
        <UiButton variant="outline" class="h-10 sm:h-9" :loading="checking" :disabled="loading" @click="runHealthCheck()"><Activity v-if="!checking" class="size-4" />{{ checking ? '巡检中…' : '立即巡检' }}</UiButton>
        <UiButton variant="outline" class="h-10 sm:h-9" @click="openDuplicates"><Layers class="size-4" />重复检测</UiButton>
        <UiButton variant="outline" class="h-10 sm:h-9" @click="openBrokenIcons"><ImageOff class="size-4" />破图治理</UiButton>
        <UiButton variant="outline" class="h-10 sm:h-9" @click="$router.push(targetTenantId ? '/admin/public-import' : '/admin/import')"><Import class="size-4" />书签导入</UiButton>
        <UiButton variant="ghost" class="h-10 sm:h-9" :loading="loading" @click="loadLinks"><RefreshCw v-if="!loading" class="size-4" />刷新</UiButton>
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
        <div class="flex flex-wrap items-center gap-2">
          <UiButton size="sm" class="h-10 flex-1 rounded-full sm:h-8 sm:flex-none" :variant="pinnedOnly ? 'primary' : 'outline'" :aria-pressed="pinnedOnly" @click="togglePinned"><Pin class="size-3.5" />仅看置顶</UiButton>
          <UiButton size="sm" class="h-10 flex-1 rounded-full sm:h-8 sm:flex-none" :variant="abnormalOnly ? 'primary' : 'outline'" :aria-pressed="abnormalOnly" title="仅看失效或内网/超时的链接" @click="toggleAbnormal"><TriangleAlert class="size-3.5" />仅看异常</UiButton>
          <UiButton v-if="hasFilters" size="sm" variant="ghost" class="h-10 flex-1 sm:h-8 sm:flex-none" @click="resetFilters">重置筛选</UiButton>
        </div>
      </div>
      <div
        v-if="selectedCount"
        class="flex flex-col gap-2 border-b border-[var(--ui-border)] bg-[var(--ui-accent-soft)]/60 px-3 py-2.5 sm:flex-row sm:flex-wrap sm:items-center sm:px-4"
        role="toolbar"
        aria-label="批量操作"
      >
        <div class="flex min-w-0 items-center gap-2 text-sm">
          <span class="font-medium tabular-nums">已选 {{ selectedCount }} 条</span>
          <button v-if="selectedCount < total" type="button" class="text-[var(--ui-accent)] hover:underline" @click="selectAllFiltered">选择全部 {{ total }} 条</button>
          <button type="button" class="ml-auto inline-flex items-center gap-1 text-[var(--ui-text-muted)] hover:text-[var(--ui-text)] sm:ml-0" @click="clearSelection"><X class="size-3.5" />取消选择</button>
        </div>
        <div class="grid grid-cols-3 gap-2 sm:ml-auto sm:flex sm:flex-wrap">
          <UiButton size="sm" class="h-9 sm:h-8" :disabled="batchBusy || !categoriesReady" @click="openBatchDialog('move')"><FolderInput class="size-3.5" />移动</UiButton>
          <UiButton size="sm" class="h-9 sm:h-8" :disabled="batchBusy" @click="applyBatch('pin')"><Pin class="size-3.5" />置顶</UiButton>
          <UiButton size="sm" class="h-9 sm:h-8" :disabled="batchBusy" @click="applyBatch('unpin')"><PinOff class="size-3.5" />取消置顶</UiButton>
          <UiButton size="sm" class="h-9 sm:h-8" :disabled="batchBusy" @click="openBatchDialog('tag')"><Tag class="size-3.5" />标签</UiButton>
          <UiButton size="sm" class="h-9 sm:h-8" :disabled="batchBusy || checking" @click="runHealthCheck([...selectedIds])"><Activity class="size-3.5" />巡检</UiButton>
          <UiButton size="sm" class="h-9 sm:h-8" :disabled="batchBusy || !categoriesReady" @click="openAiOrganize('selected')"><Wand2 class="size-3.5" />AI 整理</UiButton>
          <UiButton size="sm" variant="danger-outline" class="h-9 sm:h-8" :disabled="batchBusy" @click="batchDelete"><Trash2 class="size-3.5" />删除</UiButton>
        </div>
      </div>
      <div class="relative min-h-24">
        <UiSpinner v-if="loading" overlay label="加载链接中" />
        <div v-if="pagedLinks.length" class="hidden max-h-[65vh] overflow-x-auto md:block">
          <table class="w-full text-left text-sm whitespace-nowrap tabular-nums">
            <thead class="sticky top-0 z-10 bg-[var(--ui-subtle)]/70 text-xs text-[var(--ui-text-muted)] backdrop-blur-md [&_th]:px-4 [&_th]:py-3 [&_th]:font-medium">
              <tr>
                <th scope="col" class="w-10 !pr-0">
                  <UiCheckbox :model-value="pageAllSelected" @update:model-value="togglePageSelection"><span class="sr-only">全选本页</span></UiCheckbox>
                </th>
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
              <tr v-for="row in pagedLinks" :key="row.id" class="transition-colors hover:bg-[var(--ui-hover)]" :class="{ 'bg-[var(--ui-accent-soft)]/40': selectedIds.has(row.id) }">
                <td class="w-10 !pr-0">
                  <UiCheckbox :model-value="selectedIds.has(row.id)" @update:model-value="setSelected(row.id, $event)"><span class="sr-only">选择 {{ row.title }}</span></UiCheckbox>
                </td>
                <td class="max-w-72">
                  <div class="flex items-center gap-2">
                    <span class="truncate font-medium" :title="row.title">{{ row.title }}</span>
                    <UiBadge v-if="row.isPinned" variant="warning">置顶</UiBadge>
                    <UiBadge v-if="healthOf(row)" :variant="healthOf(row)!.variant" :title="healthTitle(row)">{{ healthOf(row)!.label }}</UiBadge>
                    <UiBadge v-if="row.monitorEnabled" variant="accent" :title="row.lastLatencyMs ? `最近测速 ${row.lastLatencyMs}ms` : '已开启实时延迟监控'">
                      {{ row.lastLatencyMs ? `${row.lastLatencyMs}ms` : '监控' }}
                    </UiBadge>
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

        <div v-if="pagedLinks.length" class="flex items-center justify-between px-3 pt-3 md:hidden">
          <UiCheckbox :model-value="pageAllSelected" label="全选本页" @update:model-value="togglePageSelection" />
          <span class="text-xs text-[var(--ui-text-subtle)]">本页 {{ pagedLinks.length }} 条</span>
        </div>
        <div v-if="pagedLinks.length" class="grid grid-cols-1 gap-3 p-3 sm:grid-cols-2 md:hidden">
          <article v-for="row in pagedLinks" :key="row.id" class="min-w-0 rounded-xl border bg-[var(--ui-surface)] text-sm tabular-nums" :class="selectedIds.has(row.id) ? 'border-[var(--ui-accent)]' : 'border-[var(--ui-border)]'">
            <div class="min-w-0 space-y-2 p-3">
              <div class="flex min-w-0 items-center gap-2">
                <UiCheckbox class="shrink-0 p-1 -m-1" :model-value="selectedIds.has(row.id)" @update:model-value="setSelected(row.id, $event)"><span class="sr-only">选择 {{ row.title }}</span></UiCheckbox>
                <span class="min-w-0 flex-1 truncate font-medium" :title="row.title">{{ row.title }}</span>
                <UiBadge v-if="row.isPinned" variant="warning" class="shrink-0">置顶</UiBadge>
                <UiBadge v-if="healthOf(row)" :variant="healthOf(row)!.variant" class="shrink-0" :title="healthTitle(row)">{{ healthOf(row)!.label }}</UiBadge>
                <UiBadge v-if="row.monitorEnabled" variant="accent" class="shrink-0">
                  {{ row.lastLatencyMs ? `${row.lastLatencyMs}ms` : '监控' }}
                </UiBadge>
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
      :target-tenant-id="targetTenantId"
      @submit="submit"
    />

    <AdminAiOrganizeDialog
      v-model:open="aiOrganizeVisible"
      :links="allLinks"
      :categories="categories"
      :selected-ids="[...selectedIds]"
      :initial-mode="allLinks.length ? 'links' : 'discover'"
      :initial-scope="aiOrganizeScope"
      :target-tenant-id="targetTenantId"
      @applied="handleAiOrganizeApplied"
    />

    <UiDialog
      :open="batchDialog.open"
      :title="batchDialog.mode === 'move' ? `移动 ${selectedCount} 条链接` : `批量编辑 ${selectedCount} 条链接的标签`"
      :prevent-close="batchBusy"
      @update:open="batchDialog.open = $event"
    >
      <form class="space-y-4" @submit.prevent="submitBatchDialog">
        <div v-if="batchDialog.mode === 'move'" class="space-y-1.5">
          <label class="block text-[13px] font-medium">目标分类</label>
          <UiSelect v-model="batchDialog.categoryId" :options="filterOptions" :disabled="batchBusy" placeholder="请选择分类" />
        </div>
        <template v-else>
          <div class="space-y-1.5">
            <label class="block text-[13px] font-medium">操作</label>
            <UiSelect v-model="batchDialog.tagAction" :options="tagActionOptions" :disabled="batchBusy" />
          </div>
          <div class="space-y-1.5">
            <label for="batch-tag" class="block text-[13px] font-medium">标签</label>
            <UiInput id="batch-tag" v-model="batchDialog.tag" :maxlength="32" :disabled="batchBusy" placeholder="例如：常用" />
          </div>
        </template>
      </form>
      <template #footer>
        <UiButton :disabled="batchBusy" @click="batchDialog.open = false">取消</UiButton>
        <UiButton variant="primary" :loading="batchBusy" @click="submitBatchDialog">确定</UiButton>
      </template>
    </UiDialog>

    <UiDialog
      :open="duplicateVisible"
      title="重复链接检测"
      description="按规范化地址分组。选择每组要保留的链接，合并时会把其余链接的点击数与标签并入保留项后删除。"
      max-width="720px"
      :prevent-close="!!mergingKey"
      @update:open="duplicateVisible = $event"
    >
      <div class="relative min-h-32 space-y-3">
        <UiSpinner v-if="duplicateLoading" overlay label="检测中" />
        <UiEmpty v-if="!duplicateLoading && !duplicateGroups.length" title="没有发现重复链接" description="当前所有链接地址均唯一。" />
        <section
          v-for="group in duplicateGroups"
          :key="group.normalizedUrl"
          class="min-w-0 rounded-xl border border-[var(--ui-border)]"
        >
          <header class="flex min-w-0 items-center gap-2 border-b border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2">
            <code class="min-w-0 flex-1 truncate text-xs" :title="group.normalizedUrl">{{ group.normalizedUrl }}</code>
            <UiBadge class="shrink-0">{{ group.links.length }} 条</UiBadge>
            <UiButton
              size="sm"
              variant="primary"
              class="h-8 shrink-0"
              :loading="mergingKey === group.normalizedUrl"
              :disabled="!!mergingKey && mergingKey !== group.normalizedUrl"
              @click="mergeGroups([group])"
            >合并</UiButton>
          </header>
          <ul class="divide-y divide-[var(--ui-border)]">
            <li v-for="link in group.links" :key="link.id">
              <label class="flex min-w-0 cursor-pointer items-center gap-3 px-3 py-2 text-sm hover:bg-[var(--ui-hover)]">
                <input
                  v-model="keepChoice[group.normalizedUrl]"
                  type="radio"
                  class="size-4 shrink-0 accent-[var(--ui-accent)]"
                  :name="'keep-' + group.normalizedUrl"
                  :value="link.id"
                  :disabled="!!mergingKey"
                />
                <div class="min-w-0 flex-1">
                  <div class="flex min-w-0 items-center gap-2">
                    <span class="truncate font-medium" :title="link.title">{{ link.title }}</span>
                    <UiBadge v-if="keepChoice[group.normalizedUrl] === link.id" variant="success" class="shrink-0">保留</UiBadge>
                    <UiBadge v-if="link.isPinned" variant="warning" class="shrink-0">置顶</UiBadge>
                  </div>
                  <div class="flex min-w-0 flex-wrap gap-x-3 text-xs text-[var(--ui-text-muted)]">
                    <span class="max-w-full truncate">{{ link.categoryName || '未分类' }}</span>
                    <span class="tabular-nums">点击 {{ link.clickCount }}</span>
                    <span v-if="link.tags" class="max-w-full truncate">标签 {{ link.tags }}</span>
                  </div>
                  <span class="block truncate text-xs text-[var(--ui-text-subtle)]" :title="link.url">{{ link.url }}</span>
                </div>
              </label>
            </li>
          </ul>
        </section>
      </div>
      <template #footer>
        <UiButton :disabled="!!mergingKey" @click="duplicateVisible = false">关闭</UiButton>
        <UiButton
          v-if="duplicateGroups.length > 1"
          variant="primary"
          :loading="mergingKey === '*'"
          :disabled="!!mergingKey"
          @click="mergeGroups(duplicateGroups)"
        >全部合并（{{ duplicateGroups.length }} 组）</UiButton>
      </template>
    </UiDialog>

    <UiDialog
      :open="brokenVisible"
      title="破图集中治理"
      description="扫描缺失图标、无效地址或加载失败的链接图标，支持单条或一键批量重抓站点图标。"
      max-width="720px"
      :prevent-close="!!refreshingIconId"
      @update:open="brokenVisible = $event"
    >
      <div class="relative min-h-32 space-y-2.5">
        <UiSpinner v-if="brokenLoading" overlay label="正在检测链接图标…" />
        <UiEmpty
          v-if="!brokenLoading && !brokenItems.length"
          title="所有链接图标正常"
          description="未发现缺失或无效的链接图标。"
        />
        <ul v-else-if="brokenItems.length" class="divide-y divide-[var(--ui-border)] rounded-xl border border-[var(--ui-border)]">
          <li
            v-for="item in brokenItems"
            :key="item.id"
            class="flex flex-wrap items-center justify-between gap-3 px-3.5 py-2.5 text-sm hover:bg-[var(--ui-hover)]"
          >
            <div class="min-w-0 flex-1">
              <div class="flex min-w-0 items-center gap-2">
                <span class="truncate font-medium" :title="item.title">{{ item.title }}</span>
                <UiBadge :variant="brokenReasonMeta(item.reason).variant" class="shrink-0">
                  {{ brokenReasonMeta(item.reason).label }}
                </UiBadge>
                <UiBadge variant="outline" class="hidden shrink-0 sm:inline-flex">{{ item.categoryName || '未分类' }}</UiBadge>
              </div>
              <p class="mt-0.5 truncate text-xs text-[var(--ui-text-subtle)]" :title="item.url">{{ item.url }}</p>
            </div>
            <UiButton
              size="sm"
              variant="outline"
              class="h-8 shrink-0"
              :loading="refreshingIconId === item.id"
              :disabled="!!refreshingIconId && refreshingIconId !== item.id"
              @click="handleRefreshIcons([item.id])"
            >
              <RefreshCw v-if="refreshingIconId !== item.id" class="size-3.5" aria-hidden="true" />重抓
            </UiButton>
          </li>
        </ul>
      </div>
      <template #footer>
        <UiButton :disabled="!!refreshingIconId" @click="brokenVisible = false">关闭</UiButton>
        <UiButton
          v-if="brokenItems.length"
          variant="primary"
          :loading="refreshingIconId === '*'"
          :disabled="!!refreshingIconId"
          @click="handleRefreshIcons(brokenItems.map(item => item.id))"
        >
          <RefreshCw v-if="refreshingIconId !== '*'" class="size-3.5" aria-hidden="true" />一键重抓全部（{{ brokenItems.length }}）
        </UiButton>
      </template>
    </UiDialog>
  </div>
</template>
