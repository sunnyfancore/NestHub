<script setup lang="ts">
import { ChevronDown, ChevronRight, ChevronsDownUp, ChevronsUpDown, GripVertical, Pencil, Plus, RefreshCw, RotateCcw, Search, Trash2, Wand2 } from 'lucide-vue-next'
import { UiAlert, UiBadge, UiButton, UiEmpty, UiInput, UiSpinner } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import ConfiguredIcon from '@/components/icons/ConfiguredIcon.vue'
import Sortable from 'sortablejs'
import { computed, nextTick, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getAdminCategories } from '@/api/admin'
import { deleteCategory, updateCategory, createCategory, sortCategories } from '@/api/categories'
import { notifyPortalDataChanged } from '@/lib/portalEvents'
import PortalCategoryDialog from '@/components/portal/PortalCategoryDialog.vue'
import AdminAiOrganizeDialog from '@/components/admin/AdminAiOrganizeDialog.vue'
import type {
  AdminCategoryItem,
  PortalCategory,
  PortalCategoryOption,
  SavePortalCategoryRequest,
} from '@/types/models'

interface TreeNode {
  item: AdminCategoryItem
  children: AdminCategoryItem[]
}

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)

const loading = ref(false)
const saving = ref(false)
const items = ref<AdminCategoryItem[]>([])
const dialogVisible = ref(false)
const aiOrganizeVisible = ref(false)
const editingCategory = ref<PortalCategory | null>(null)
const treeRef = ref<HTMLElement | null>(null)
const sortables: { destroy(): void }[] = []
const keyword = ref('')
const query = computed(() => keyword.value.trim().toLocaleLowerCase())
const sorting = ref(false)
const expandedNodes = ref<Record<string, boolean>>({})

const tree = computed<TreeNode[]>(() => {
  const parents = items.value.filter((i) => !i.parentId)
  return parents.map((p) => ({
    item: p,
    children: items.value.filter((i) => i.parentId === p.id),
  }))
})

// 命中父分类时保留整个分支，否则只显示匹配的子分类及其父级。
const visibleTree = computed<TreeNode[]>(() => {
  if (!query.value) return tree.value
  const matches = (item: AdminCategoryItem) => item.name.toLocaleLowerCase().includes(query.value)
  return tree.value.flatMap(node => {
    if (matches(node.item)) return [node]
    const children = node.children.filter(matches)
    return children.length ? [{ item: node.item, children }] : []
  })
})

function isExpanded(id: string) {
  return !!query.value || !!expandedNodes.value[id]
}

function toggleAll(expand: boolean) {
  for (const node of tree.value) {
    expandedNodes.value[node.item.id] = expand
  }
}

function toggleExpand(node: TreeNode) {
  expandedNodes.value[node.item.id] = !expandedNodes.value[node.item.id]
}

const parentOptions = computed<PortalCategoryOption[]>(() =>
  items.value
    .filter((item) => !item.parentId)
    .map((item) => ({
      id: item.id,
      parentId: item.parentId,
      name: item.name,
      level: 1,
    })),
)

const loadError = ref('')
let categoriesRequestId = 0
async function load() {
  const requestId = ++categoriesRequestId
  loading.value = true
  loadError.value = ''
  try {
    const result = await getAdminCategories(targetTenantId.value)
    if (requestId !== categoriesRequestId) return
    items.value = result
  } catch (error: any) {
    if (requestId === categoriesRequestId) loadError.value = error?.response?.data?.message || '分类读取失败，请重新加载。'
  } finally {
    if (requestId === categoriesRequestId) loading.value = false
  }
}

function openCreate(parentId?: string) {
  editingCategory.value = null
  dialogVisible.value = true
  _defaultParentId.value = parentId || null
}

const _defaultParentId = ref<string | null>(null)

function openEdit(item: AdminCategoryItem) {
  editingCategory.value = {
    id: item.id,
    parentId: item.parentId,
    name: item.name,
    description: item.description,
    icon: item.icon,
    sortOrder: item.sortOrder,
    isPrivate: Boolean(item.isPrivate),
    links: [],
    children: [],
  }
  dialogVisible.value = true
}

async function submit(payload: SavePortalCategoryRequest) {
  if (saving.value) return
  saving.value = true
  try {
    if (editingCategory.value) {
      await updateCategory(editingCategory.value.id, payload, targetTenantId.value)
      toast.success('分类已更新。')
    } else {
      await createCategory(payload, targetTenantId.value)
      toast.success('分类已创建。')
    }
    dialogVisible.value = false
    notifyPortalDataChanged()
    await load()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '分类保存失败。')
  } finally {
    saving.value = false
  }
}

async function remove(item: AdminCategoryItem) {
  const hasChildren = items.value.some((i) => i.parentId === item.id)
  if (hasChildren) {
    toast.warning('该分类下有子分类，请先删除或移动子分类。')
    return
  }
  const tenantId = targetTenantId.value
  const confirmed = await confirmDialog({
    title: '移入回收站', message: `确认将分类「${item.name}」及其下属链接移入回收站吗？30 天内可在回收站随时恢复。`, confirmText: '移入回收站', variant: 'danger',
  })
  if (!confirmed || targetTenantId.value !== tenantId) return
  try {
    await deleteCategory(item.id, targetTenantId.value)
    toast.success('分类已移入回收站。')
    notifyPortalDataChanged()
    await load()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '分类删除失败。')
  }
}

function destroySortables() {
  for (const instance of sortables.splice(0)) instance.destroy()
}

// 只提交完整的同级列表。读取拖拽顺序后恢复 DOM，让 Vue 根据刷新结果重排。
function bindSorting(container: HTMLElement, siblings: AdminCategoryItem[], level: 'parent' | 'child') {
  if (siblings.length < 2) return
  const ids = new Set(siblings.map(item => item.id))
  const tenantId = targetTenantId.value
  sortables.push(Sortable.create(container, {
    animation: 160,
    draggable: `.${level}-row`,
    handle: `.${level}-handle`,
    delay: 280,
    delayOnTouchOnly: true,
    touchStartThreshold: 8,
    fallbackTolerance: 8,
    ghostClass: 'opacity-30',
    onEnd: async ({ item, oldIndex, newIndex }: { item: HTMLElement; oldIndex?: number; newIndex?: number }) => {
      if (oldIndex === undefined || oldIndex === newIndex || item.parentElement !== container) return
      const orderedIds = Array.from(container.children, el => el.getAttribute('data-id') || '')
      item.remove()
      container.insertBefore(item, container.children.item(oldIndex))
      if (query.value || sorting.value || loading.value || tenantId !== targetTenantId.value) return
      if (orderedIds.length !== ids.size || new Set(orderedIds).size !== ids.size || !orderedIds.every(id => ids.has(id))) return
      sorting.value = true
      try {
        await sortCategories(orderedIds, tenantId)
        notifyPortalDataChanged()
        toast.success(level === 'parent' ? '分类排序已更新。' : '子分类排序已更新。')
      } catch (error: any) {
        toast.error(error?.response?.data?.message || '排序失败。')
      } finally {
        sorting.value = false
        if (tenantId === targetTenantId.value) await load()
      }
    },
  }))
}

function initSortables() {
  destroySortables()
  if (!treeRef.value || query.value || loading.value || sorting.value) return
  bindSorting(treeRef.value, tree.value.map(node => node.item), 'parent')
  const children = treeRef.value.querySelectorAll<HTMLElement>('.child-list')
  tree.value.forEach((node, index) => {
    const container = children[index]
    if (container) bindSorting(container, node.children, 'child')
  })
}

/** 屏幕阅读器播报的排序结果。 */
const sortAnnouncement = ref('')

/**
 * 键盘排序：在拖拽手柄上按 ↑/↓ 将分类与相邻同级交换位置并立即保存，
 * 保存后把焦点还给该分类的手柄，便于连续调整。
 */
async function handleSortKey(event: KeyboardEvent, item: AdminCategoryItem, level: 'parent' | 'child') {
  if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return
  event.preventDefault()
  if (query.value || sorting.value || loading.value) return
  const siblings = level === 'parent'
    ? tree.value.map(node => node.item)
    : tree.value.find(node => node.item.id === item.parentId)?.children ?? []
  const index = siblings.findIndex(sibling => sibling.id === item.id)
  const target = index + (event.key === 'ArrowUp' ? -1 : 1)
  if (index < 0 || target < 0 || target >= siblings.length) return

  const orderedIds = siblings.map(sibling => sibling.id)
  ;[orderedIds[index], orderedIds[target]] = [orderedIds[target], orderedIds[index]]
  // 本地先交换两项在数组中的位置，同级顺序立即生效，其余分类不受影响。
  const a = items.value.findIndex(entry => entry.id === siblings[index].id)
  const b = items.value.findIndex(entry => entry.id === siblings[target].id)
  const reordered = [...items.value]
  ;[reordered[a], reordered[b]] = [reordered[b], reordered[a]]
  items.value = reordered

  const tenantId = targetTenantId.value
  sorting.value = true
  try {
    await sortCategories(orderedIds, tenantId)
    notifyPortalDataChanged()
    sortAnnouncement.value = `「${item.name}」已移至第 ${target + 1} 位，共 ${siblings.length} 项。`
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '排序失败。')
  } finally {
    sorting.value = false
    if (tenantId === targetTenantId.value) {
      await load()
      await nextTick()
      treeRef.value?.querySelector<HTMLElement>(`[data-id="${CSS.escape(item.id)}"] .${level}-handle`)?.focus()
    }
  }
}

// 排序接口要求每次只提交一组同级分类。
async function resetSortOrder() {
  const tenantId = targetTenantId.value
  const confirmed = await confirmDialog({
    title: '重置排序', message: '将按当前显示顺序重新分配排序值（步长 10），确认继续？', confirmText: '重置排序',
  })
  if (!confirmed || query.value || sorting.value || loading.value || tenantId !== targetTenantId.value) return
  sorting.value = true
  try {
    const groups = [tree.value.map(node => node.item), ...tree.value.map(node => node.children)]
    for (const group of groups) {
      if (group.length) await sortCategories(group.map(item => item.id), tenantId)
    }
    toast.success('排序已重置。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '重置失败。')
  } finally {
    sorting.value = false
    if (tenantId === targetTenantId.value) await load()
  }
}

watch(() => route.path, () => {
  dialogVisible.value = false
  aiOrganizeVisible.value = false
  items.value = []
  keyword.value = ''
  expandedNodes.value = {}
  void load()
})
watch([tree, query, loading, sorting], initSortables, { flush: 'post' })

onMounted(load)
onBeforeUnmount(() => {
  ++categoriesRequestId
  destroySortables()
})
</script>

<template>
  <div class="min-w-0 space-y-5 text-[var(--ui-text)]">
    <header class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1.5">
        <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">{{ targetTenantId ? '公共分类' : '分类管理' }}</h1>
        <UiBadge v-if="targetTenantId" variant="accent">公共空间</UiBadge>
        <UiBadge class="tabular-nums">{{ tree.length }} 个一级 · {{ items.length - tree.length }} 个二级</UiBadge>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <UiButton variant="outline" class="h-10 flex-1 sm:h-9 sm:flex-none" :disabled="sorting || saving" @click="aiOrganizeVisible = true">
          <Wand2 class="size-4 text-[var(--ui-accent)]" />{{ items.length ? 'AI 整理分类' : 'AI 建分类 & 发现好站' }}
        </UiButton>
        <UiButton variant="primary" class="h-10 flex-1 sm:h-9 sm:flex-none" :disabled="sorting || saving" @click="openCreate()"><Plus class="size-4" />添加分类</UiButton>
      </div>
    </header>
    <UiAlert v-if="loadError" variant="warning" :title="loadError">
      <template #action><UiButton size="sm" :loading="loading" @click="load">重新加载</UiButton></template>
    </UiAlert>
    <section class="min-w-0 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs">
      <div class="flex flex-col gap-2 border-b border-[var(--ui-border)] p-3 sm:flex-row sm:flex-wrap sm:items-center sm:p-4">
        <UiInput v-model="keyword" clearable placeholder="搜索分类" aria-label="搜索分类" class="h-10 sm:mr-auto sm:h-9 sm:max-w-xs">
          <template #prefix><Search class="size-4" /></template>
        </UiInput>
        <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
          <UiButton class="h-10 sm:h-9" :disabled="!!query" @click="toggleAll(true)"><ChevronsUpDown class="size-4" />全部展开</UiButton>
          <UiButton class="h-10 sm:h-9" :disabled="!!query" @click="toggleAll(false)"><ChevronsDownUp class="size-4" />全部折叠</UiButton>
          <UiButton class="h-10 sm:h-9" :disabled="!!query || loading || sorting || !tree.length" @click="resetSortOrder"><RotateCcw class="size-4" />重置排序</UiButton>
          <UiButton class="h-10 sm:h-9" :disabled="sorting" :loading="loading" @click="load"><RefreshCw v-if="!loading" class="size-4" />刷新</UiButton>
        </div>
      </div>
      <p class="bg-[var(--ui-subtle)] px-3 py-2.5 text-xs text-[var(--ui-text-muted)] sm:px-4" role="status">
        {{ query ? '搜索筛选状态下暂不可拖拽排序' : '拖动左侧手柄可调整同级分类顺序，触屏设备请先长按；键盘聚焦手柄后可用 ↑ / ↓ 方向键移动。' }}
      </p>
      <p class="sr-only" aria-live="polite">{{ sortAnnouncement }}</p>
      <div class="relative min-h-24">
        <UiSpinner v-if="loading || sorting" overlay :label="sorting ? '正在保存排序' : '正在加载分类'" />
        <div ref="treeRef" class="divide-y divide-[var(--ui-border)]">
          <div v-for="node in visibleTree" :key="node.item.id" class="parent-row" :data-id="node.item.id">
            <!-- 手机端拆成两行：首行为拖拽/展开/名称，次行为统计徽标与操作按钮；md 起合并为单行。 -->
            <div class="flex min-w-0 flex-wrap items-center gap-x-1 gap-y-0.5 px-2 py-2 hover:bg-[var(--ui-hover)] md:flex-nowrap md:gap-2 md:px-4 md:py-3">
              <button type="button" :disabled="!!query || sorting || loading" title="拖拽排序（键盘可用 ↑ / ↓ 调整）" :aria-label="'排序 ' + node.item.name + '，拖拽或按上下方向键调整顺序'" aria-keyshortcuts="ArrowUp ArrowDown"
                @keydown="handleSortKey($event, node.item, 'parent')"
                class="parent-handle grid size-10 shrink-0 cursor-grab place-items-center rounded-md text-[var(--ui-text-subtle)] hover:text-[var(--ui-accent)] active:cursor-grabbing disabled:cursor-not-allowed disabled:opacity-35 md:size-auto md:p-1">
                <GripVertical class="size-4" />
              </button>
              <UiButton v-if="node.children.length" size="icon" variant="ghost" class="size-10 shrink-0 md:h-8 md:w-6" :disabled="!!query"
                :aria-label="(isExpanded(node.item.id) ? '折叠 ' : '展开 ') + node.item.name" :aria-expanded="isExpanded(node.item.id)" @click="toggleExpand(node)">
                <ChevronDown v-if="isExpanded(node.item.id)" class="size-4" />
                <ChevronRight v-else class="size-4" />
              </UiButton>
              <span v-else class="w-10 shrink-0 md:w-6" />
              <ConfiguredIcon :icon="node.item.icon" :fallback="isExpanded(node.item.id) ? 'folder-open' : 'folder'" icon-class="size-4 shrink-0 text-[var(--ui-accent)]" />
              <span class="min-w-0 flex-1 truncate pl-1 text-sm font-semibold md:flex-initial md:pl-0" :title="node.item.name">{{ node.item.name }}</span>
              <div class="flex w-full min-w-0 items-center gap-1.5 pl-2 md:w-auto md:flex-1 md:gap-3 md:pl-1">
                <div class="flex min-w-0 flex-wrap items-center gap-1.5 md:gap-3">
                  <UiBadge v-if="node.item.isPrivate" variant="warning">私密</UiBadge>
                  <UiBadge v-if="node.children.length" variant="accent">{{ node.children.length }} 个子分类</UiBadge>
                  <UiBadge variant="outline">{{ node.item.linkCount }} 链接</UiBadge>
                </div>
                <div class="ml-auto flex shrink-0">
                  <UiButton size="icon" variant="ghost" class="size-10 md:size-8" aria-label="添加子分类" title="添加子分类" @click="openCreate(node.item.id)"><Plus class="size-4" /></UiButton>
                  <UiButton size="icon" variant="ghost" class="size-10 md:size-8" aria-label="编辑分类" title="编辑分类" @click="openEdit(node.item)"><Pencil class="size-4" /></UiButton>
                  <UiButton size="icon" variant="ghost" class="size-10 text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)] md:size-8" aria-label="删除分类" title="删除分类" @click="remove(node.item)"><Trash2 class="size-4" /></UiButton>
                </div>
              </div>
            </div>
            <div v-show="isExpanded(node.item.id)" class="child-list ml-4 sm:ml-8 md:ml-12">
              <div v-for="child in node.children" :key="child.id" :data-id="child.id"
                class="child-row relative pl-3 before:absolute before:inset-y-0 before:left-0 before:border-l before:border-[var(--ui-border-strong)] last:before:bottom-[calc(100%-1.75rem)] md:last:before:bottom-1/2 after:absolute after:top-7 after:left-0 after:w-3 after:border-t after:border-[var(--ui-border-strong)] md:after:top-1/2">
                <div class="flex min-w-0 flex-wrap items-center gap-x-1 gap-y-0.5 px-2 py-2 hover:bg-[var(--ui-hover)] md:flex-nowrap md:gap-2 md:px-4 md:py-3">
                  <button type="button" :disabled="!!query || sorting || loading" title="拖拽排序（键盘可用 ↑ / ↓ 调整）" :aria-label="'排序 ' + child.name + '，拖拽或按上下方向键调整顺序'" aria-keyshortcuts="ArrowUp ArrowDown"
                    @keydown="handleSortKey($event, child, 'child')"
                    class="child-handle grid size-10 shrink-0 cursor-grab place-items-center rounded-md text-[var(--ui-text-subtle)] hover:text-[var(--ui-accent)] active:cursor-grabbing disabled:cursor-not-allowed disabled:opacity-35 md:size-auto md:p-1">
                    <GripVertical class="size-4" />
                  </button>
                  <ConfiguredIcon :icon="child.icon" fallback="folder" icon-class="size-4 shrink-0 text-[var(--ui-accent)]" />
                  <span class="min-w-0 flex-1 truncate pl-1 text-sm font-medium md:flex-initial md:pl-0" :title="child.name">{{ child.name }}</span>
                  <div class="flex w-full min-w-0 items-center gap-1.5 pl-2 md:w-auto md:flex-1 md:gap-3 md:pl-1">
                    <UiBadge v-if="child.isPrivate" variant="warning">私密</UiBadge>
                    <UiBadge variant="outline">{{ child.linkCount }} 链接</UiBadge>
                    <div class="ml-auto flex shrink-0">
                      <UiButton size="icon" variant="ghost" class="size-10 md:size-8" aria-label="编辑分类" title="编辑分类" @click="openEdit(child)"><Pencil class="size-4" /></UiButton>
                      <UiButton size="icon" variant="ghost" class="size-10 text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)] md:size-8" aria-label="删除分类" title="删除分类" @click="remove(child)"><Trash2 class="size-4" /></UiButton>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
        <UiEmpty v-if="!loading && !loadError && !visibleTree.length" :title="query ? '没有匹配的分类' : '暂无分类'">
          <template #action>
            <UiButton v-if="query" @click="keyword = ''">清除筛选</UiButton>
            <UiButton v-else variant="primary" @click="openCreate()">添加分类</UiButton>
          </template>
        </UiEmpty>
      </div>
    </section>

    <PortalCategoryDialog
      v-model="dialogVisible"
      :category="editingCategory"
      :parent-options="parentOptions"
      :default-parent-id="_defaultParentId"
      :submitting="saving"
      @submit="submit"
    />

    <AdminAiOrganizeDialog
      v-model:open="aiOrganizeVisible"
      :categories="items"
      :initial-mode="items.length ? 'categories' : 'discover'"
      :target-tenant-id="targetTenantId"
      @applied="notifyPortalDataChanged(); load()"
    />
  </div>
</template>
