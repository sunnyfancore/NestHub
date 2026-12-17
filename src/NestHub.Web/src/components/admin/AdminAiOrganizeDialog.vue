<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  ArrowRight,
  Check,
  Compass,
  ExternalLink,
  FolderPlus,
  FolderTree,
  Link2,
  Pencil,
  ShieldCheck,
  Sparkles,
  Square,
  Tag,
  Wand2,
} from 'lucide-vue-next'
import {
  applyAiCategories,
  applyAiDiscover,
  applyAiOrganize,
  applyAiTags,
  getAiConfig,
  planAiCategories,
  planAiDiscover,
  planAiTags,
  previewAiOrganize,
} from '@/api/admin'
import { UiAlert, UiBadge, UiButton, UiCheckbox, UiDialog, UiEmpty, UiInput, UiSelect, UiSpinner } from '@/components/ui'
import { ensureFontAwesome, normalizeFaClass } from '@/composables/useFontAwesome'
import { toast } from '@/composables/useFeedback'
import { cn } from '@/lib/utils'
import type {
  AdminCategoryItem,
  AdminLinkItem,
  AiCategoryAction,
  AiCategoryActionType,
  AiCategoryPlanOptions,
  AiDiscoverApplyItem,
  AiDiscoverCategoryMode,
  AiDiscoverItem,
  AiDiscoverRegion,
  AiExtraCategory,
  AiOrganizeChangeInput,
  AiOrganizeOptions,
  AiOrganizeSuggestion,
  AiTagMergeGroup,
} from '@/types/models'

type CenterTab = 'discover' | 'categories' | 'links' | 'tags'
type ScopeMode = 'missing' | 'all' | 'selected'
type LinkFilter = 'changed' | 'recat' | 'newcat' | 'title' | 'meta' | 'all'

const props = defineProps<{
  open: boolean
  links?: AdminLinkItem[]
  categories: AdminCategoryItem[]
  selectedIds?: string[]
  initialMode?: CenterTab
  initialScope?: ScopeMode
  targetTenantId?: string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  applied: []
}>()

const router = useRouter()

const activeTab = ref<CenterTab>('links')

// ── Shared AI status ──
const aiChecked = ref(false)
const aiEnabled = ref(false)
const aiInherited = ref(false)
const aiModel = ref('')
const aiLoadError = ref('')
const savedCustomPrompt = ref('')
const extraPrompt = ref('')
/** 应用大范围 AI 调整前默认在服务端生成一份 JSON 快照，方便在「数据备份」中一键回滚。 */
const autoSnapshot = ref(true)

let runSeq = 0

// ── Private category guard (frontend pre-filter; backend enforces authoritatively) ──
const privateCategoryIds = computed(() => {
  const byId = new Map(props.categories.map(c => [c.id, c]))
  const set = new Set<string>()
  for (const cat of props.categories) {
    let cur: AdminCategoryItem | undefined = cat
    const visited = new Set<string>()
    while (cur && !visited.has(cur.id)) {
      if (cur.isPrivate) {
        set.add(cat.id)
        break
      }
      visited.add(cur.id)
      cur = cur.parentId ? byId.get(cur.parentId) : undefined
    }
  }
  return set
})

const visibleCategories = computed(() =>
  props.categories.filter(c => !privateCategoryIds.value.has(c.id)),
)
const localPrivateCategoryCount = computed(() => props.categories.length - visibleCategories.value.length)

const categoryPathMap = computed(() => {
  const byId = new Map(visibleCategories.value.map(c => [c.id, c]))
  const map = new Map<string, string>()
  for (const c of visibleCategories.value) {
    const parent = c.parentId ? byId.get(c.parentId) : undefined
    map.set(c.id, parent ? `${parent.name} / ${c.name}` : c.name)
  }
  return map
})

const categorySelectOptions = computed(() =>
  visibleCategories.value.map(c => ({
    value: c.id,
    label: categoryPathMap.value.get(c.id) || c.name,
  })),
)

// ── Tab 1: Category Architect (自动整理分类) ──
const catStage = ref<'config' | 'running' | 'review'>('config')
const catOptions = ref<AiCategoryPlanOptions>({
  mergeDuplicates: true,
  buildHierarchy: true,
  optimizeNamesAndIcons: true,
  reorderByUsage: true,
  cleanEmpty: true,
  maxRootCategories: 10,
})
const maxRootSelectOptions = [
  { value: '0', label: '不限制' },
  { value: '6', label: '≤ 6 个（极简）' },
  { value: '8', label: '≤ 8 个（紧凑）' },
  { value: '10', label: '≤ 10 个（推荐）' },
  { value: '12', label: '≤ 12 个（宽松）' },
]
const maxRootModel = computed({
  get: () => String(catOptions.value.maxRootCategories),
  set: (v: string) => { catOptions.value.maxRootCategories = Number(v) || 0 },
})
const catSummary = ref('')
const catActions = ref<Array<AiCategoryAction & { _key: string }>>([])
const catCheckedKeys = ref(new Set<string>())
const catApplying = ref(false)
const catError = ref('')

const ACTION_META: Record<AiCategoryActionType, { label: string; variant: 'accent' | 'success' | 'warning' | 'danger' | 'default' }> = {
  create: { label: '新建分类', variant: 'accent' },
  rename: { label: '优化名称/图标', variant: 'default' },
  reparent: { label: '调整层级', variant: 'success' },
  merge: { label: '合并分类', variant: 'warning' },
  reorder: { label: '调整排序', variant: 'default' },
  delete_empty: { label: '清理空分类', variant: 'danger' },
}

const hasAnyCatOption = computed(
  () =>
    catOptions.value.mergeDuplicates ||
    catOptions.value.buildHierarchy ||
    catOptions.value.optimizeNamesAndIcons ||
    catOptions.value.reorderByUsage ||
    catOptions.value.cleanEmpty,
)

async function runCategoryPlan() {
  if (catStage.value === 'running' || catApplying.value) return
  if (!aiEnabled.value) {
    toast.warning('请先在「站点设置 → AI 助手」启用并配置 AI 接口。')
    return
  }
  if (!hasAnyCatOption.value) {
    toast.warning('请至少勾选一项分类整理策略。')
    return
  }
  if (!visibleCategories.value.length) {
    toast.warning('当前没有可整理的非私密分类。')
    return
  }

  const seq = ++runSeq
  const tenant = props.targetTenantId
  catStage.value = 'running'
  catError.value = ''
  catSummary.value = ''
  catActions.value = []
  catCheckedKeys.value = new Set()
  void ensureFontAwesome().catch(() => {})

  try {
    const res = await planAiCategories(
      { ...catOptions.value, customPrompt: extraPrompt.value.trim() || undefined },
      tenant,
    )
    if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
    catSummary.value = res.summary || ''
    const keyed = (res.actions || []).map((act, idx) => ({ ...act, _key: `${act.action}-${act.categoryId || act.tempId || idx}-${idx}` }))
    catActions.value = keyed
    catCheckedKeys.value = new Set(keyed.map(a => a._key))
    catStage.value = 'review'
  } catch (error: any) {
    if (seq !== runSeq || !props.open) return
    catError.value = error?.response?.data?.message || error?.message || '生成分类整理方案失败。'
    catStage.value = 'config'
  }
}

function toggleCatKey(key: string, checked: boolean) {
  const next = new Set(catCheckedKeys.value)
  if (checked) next.add(key)
  else next.delete(key)
  catCheckedKeys.value = next
}

async function confirmApplyCategories() {
  if (catApplying.value) return
  const chosen = catActions.value.filter(a => catCheckedKeys.value.has(a._key))
  if (!chosen.length) {
    toast.warning('请先勾选至少一条分类调整动作。')
    return
  }
  const seq = ++runSeq
  const tenant = props.targetTenantId
  catApplying.value = true
  try {
    const payload: AiCategoryAction[] = chosen.map(({ _key: _omit, ...rest }) => rest)
    const res = await applyAiCategories(payload, tenant, autoSnapshot.value)
    if (seq !== runSeq || tenant !== props.targetTenantId) return
    const parts: string[] = []
    if (res.created) parts.push(`新建 ${res.created} 个`)
    if (res.renamed) parts.push(`优化命名/图标 ${res.renamed} 个`)
    if (res.reparented) parts.push(`调整层级 ${res.reparented} 个`)
    if (res.merged) parts.push(`合并 ${res.merged} 个`)
    if (res.reordered) parts.push(`重排 ${res.reordered} 个`)
    if (res.deleted) parts.push(`移入回收站 ${res.deleted} 个`)
    const snapHint = res.snapshotFile ? '（已自动留底快照，可在数据备份恢复）' : ''
    toast.success(`分类自动整理完成：${parts.length ? parts.join('，') : '无变更'}${snapHint}。`)
    emit('applied')
    emit('update:open', false)
  } catch (error: any) {
    if (seq === runSeq) toast.error(error?.response?.data?.message || '应用分类调整失败。')
  } finally {
    if (seq === runSeq) catApplying.value = false
  }
}

// ── Tab 2: Smart Bookmark Organizer 2.0 (书签深度整理) ──
const linkStage = ref<'config' | 'running' | 'review'>('config')
const scope = ref<ScopeMode>('missing')
const linkOptions = ref<AiOrganizeOptions>({
  cleanTitle: true,
  fillDescription: true,
  fillTags: true,
  recategorize: true,
  allowNewCategories: true,
  onlyMissingMeta: true,
  fetchMeta: false,
})
const applyFields = ref({ title: true, description: true, tags: true, category: true })
const linkFilter = ref<LinkFilter>('changed')
const editingRowId = ref('')

const analyzingLinks = ref(false)
const stopRequested = ref(false)
const applyingLinks = ref(false)
const processedCount = ref(0)
const totalCount = ref(0)
const currentBatch = ref(0)
const totalBatches = ref(0)
const batchErrors = ref<string[]>([])
const failedChunks = ref<AdminLinkItem[][]>([])
const suggestions = ref<AiOrganizeSuggestion[]>([])
const checkedLinkIds = ref(new Set<string>())

const allPropsLinks = computed(() => props.links ?? [])
const visibleLinks = computed(() =>
  allPropsLinks.value.filter(link => link.categoryId && !privateCategoryIds.value.has(link.categoryId)),
)
const localPrivateLinkCount = computed(() => allPropsLinks.value.length - visibleLinks.value.length)
const missingMetaLinks = computed(() =>
  visibleLinks.value.filter(link => !link.description?.trim() || !link.tags?.trim()),
)
const selectedVisibleLinks = computed(() => {
  const sel = new Set(props.selectedIds ?? [])
  return visibleLinks.value.filter(link => sel.has(link.id))
})
const targetLinks = computed(() => {
  if (scope.value === 'selected') return selectedVisibleLinks.value
  if (scope.value === 'missing') return missingMetaLinks.value
  return visibleLinks.value
})

const hasAnyLinkOption = computed(
  () => linkOptions.value.cleanTitle || linkOptions.value.fillDescription || linkOptions.value.fillTags || linkOptions.value.recategorize,
)
const progressPercent = computed(() =>
  totalCount.value ? Math.min(100, Math.round((processedCount.value / totalCount.value) * 100)) : 0,
)

function itemHasChanged(item: AiOrganizeSuggestion): boolean {
  return (
    item.title !== item.currentTitle ||
    item.description !== item.currentDescription ||
    item.tags !== item.currentTags ||
    item.isNewCategory ||
    item.categoryId !== item.currentCategoryId
  )
}

const changedLinkItems = computed(() => suggestions.value.filter(itemHasChanged))
const filteredLinkItems = computed(() => {
  const list = suggestions.value
  switch (linkFilter.value) {
    case 'recat':
      return list.filter(i => i.isNewCategory || i.categoryId !== i.currentCategoryId)
    case 'newcat':
      return list.filter(i => i.isNewCategory)
    case 'title':
      return list.filter(i => i.title !== i.currentTitle)
    case 'meta':
      return list.filter(i => i.description !== i.currentDescription || i.tags !== i.currentTags)
    case 'all':
      return list
    default:
      return changedLinkItems.value
  }
})

const newCategoryLabels = computed(() => {
  const names = new Set<string>()
  for (const item of suggestions.value) {
    if (checkedLinkIds.value.has(item.id) && item.isNewCategory && item.categoryName) {
      const parentName = item.newCategoryParentId ? categoryPathMap.value.get(item.newCategoryParentId) : ''
      names.add(parentName ? `${parentName} / ${item.categoryName}` : item.categoryName)
    }
  }
  return [...names]
})

async function runSingleBatchWithRetry(
  chunk: AdminLinkItem[],
  plannedNew: AiExtraCategory[],
  tenant?: string,
): Promise<AiOrganizeSuggestion[]> {
  try {
    const res = await previewAiOrganize(
      {
        linkIds: chunk.map(item => item.id),
        options: { ...linkOptions.value },
        extraCategories: plannedNew,
        customPrompt: extraPrompt.value.trim() || undefined,
      },
      tenant,
    )
    return res.items || []
  } catch (firstErr) {
    // 批次较大导致超时或模型输出截断时，自动二分拆小重试一次。
    if (chunk.length <= 4) throw firstErr
    const mid = Math.ceil(chunk.length / 2)
    const left = await previewAiOrganize(
      {
        linkIds: chunk.slice(0, mid).map(item => item.id),
        options: { ...linkOptions.value },
        extraCategories: plannedNew,
        customPrompt: extraPrompt.value.trim() || undefined,
      },
      tenant,
    )
    const right = await previewAiOrganize(
      {
        linkIds: chunk.slice(mid).map(item => item.id),
        options: { ...linkOptions.value },
        extraCategories: plannedNew,
        customPrompt: extraPrompt.value.trim() || undefined,
      },
      tenant,
    )
    return [...(left.items || []), ...(right.items || [])]
  }
}

async function startLinkOrganize() {
  if (analyzingLinks.value || applyingLinks.value) return
  if (!aiEnabled.value) {
    toast.warning('请先在「站点设置 → AI 助手」启用并配置 AI 接口。')
    return
  }
  if (!hasAnyLinkOption.value) {
    toast.warning('请至少勾选一项整理内容。')
    return
  }
  const list = targetLinks.value
  if (!list.length) {
    toast.warning('当前范围内没有需要整理的非私密书签。')
    return
  }

  const BATCH_SIZE = linkOptions.value.fetchMeta ? 10 : 15
  const seq = ++runSeq
  const tenant = props.targetTenantId
  linkStage.value = 'running'
  analyzingLinks.value = true
  stopRequested.value = false
  processedCount.value = 0
  totalCount.value = list.length
  currentBatch.value = 0
  totalBatches.value = Math.ceil(list.length / BATCH_SIZE)
  batchErrors.value = []
  failedChunks.value = []
  suggestions.value = []
  checkedLinkIds.value = new Set()
  editingRowId.value = ''
  applyFields.value = { title: true, description: true, tags: true, category: true }
  linkFilter.value = 'changed'

  const nextChecked = new Set<string>()
  const collected: AiOrganizeSuggestion[] = []
  const plannedNewMap = new Map<string, AiExtraCategory>()
  const failed: AdminLinkItem[][] = []

  try {
    for (let i = 0; i < list.length; i += BATCH_SIZE) {
      if (stopRequested.value || seq !== runSeq || !props.open || tenant !== props.targetTenantId) break
      currentBatch.value = Math.floor(i / BATCH_SIZE) + 1
      const chunk = list.slice(i, i + BATCH_SIZE)
      try {
        const items = await runSingleBatchWithRetry(chunk, [...plannedNewMap.values()], tenant)
        if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
        for (const item of items) {
          collected.push(item)
          if (item.changed) nextChecked.add(item.id)
          if (item.isNewCategory && item.categoryName) {
            const key = `${item.newCategoryParentId || ''}|${item.categoryName.toLowerCase()}`
            if (!plannedNewMap.has(key)) {
              plannedNewMap.set(key, { name: item.categoryName, parentId: item.newCategoryParentId || undefined })
            }
          }
        }
        suggestions.value = [...collected]
        checkedLinkIds.value = new Set(nextChecked)
      } catch (error: any) {
        if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
        const msg = error?.response?.data?.message || error?.message || '模型请求超时或返回异常'
        batchErrors.value.push(`第 ${currentBatch.value} 批（${chunk.length} 条）失败：${msg}`)
        failed.push(chunk)
        failedChunks.value = [...failed]
      } finally {
        if (seq === runSeq) processedCount.value = Math.min(list.length, i + chunk.length)
      }
    }
    if (seq === runSeq && props.open) linkStage.value = 'review'
  } finally {
    if (seq === runSeq) analyzingLinks.value = false
  }
}

async function retryFailedLinkBatches() {
  if (analyzingLinks.value || applyingLinks.value || !failedChunks.value.length) return
  const chunksToRetry = [...failedChunks.value]
  const seq = ++runSeq
  const tenant = props.targetTenantId
  linkStage.value = 'running'
  analyzingLinks.value = true
  stopRequested.value = false
  batchErrors.value = []
  failedChunks.value = []
  totalCount.value = chunksToRetry.reduce((sum, c) => sum + c.length, 0)
  processedCount.value = 0
  currentBatch.value = 0
  totalBatches.value = chunksToRetry.length

  const collected = [...suggestions.value]
  const nextChecked = new Set(checkedLinkIds.value)
  const plannedNewMap = new Map<string, AiExtraCategory>()
  for (const item of collected) {
    if (item.isNewCategory && item.categoryName) {
      const key = `${item.newCategoryParentId || ''}|${item.categoryName.toLowerCase()}`
      if (!plannedNewMap.has(key)) {
        plannedNewMap.set(key, { name: item.categoryName, parentId: item.newCategoryParentId || undefined })
      }
    }
  }
  const stillFailed: AdminLinkItem[][] = []

  try {
    for (let idx = 0; idx < chunksToRetry.length; idx++) {
      if (stopRequested.value || seq !== runSeq || !props.open || tenant !== props.targetTenantId) break
      currentBatch.value = idx + 1
      const chunk = chunksToRetry[idx]!
      try {
        const items = await runSingleBatchWithRetry(chunk, [...plannedNewMap.values()], tenant)
        if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
        for (const item of items) {
          collected.push(item)
          if (item.changed) nextChecked.add(item.id)
          if (item.isNewCategory && item.categoryName) {
            const key = `${item.newCategoryParentId || ''}|${item.categoryName.toLowerCase()}`
            if (!plannedNewMap.has(key)) {
              plannedNewMap.set(key, { name: item.categoryName, parentId: item.newCategoryParentId || undefined })
            }
          }
        }
        suggestions.value = [...collected]
        checkedLinkIds.value = new Set(nextChecked)
      } catch (error: any) {
        if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
        const msg = error?.response?.data?.message || error?.message || '模型请求超时或返回异常'
        batchErrors.value.push(`重试第 ${currentBatch.value} 批（${chunk.length} 条）失败：${msg}`)
        stillFailed.push(chunk)
        failedChunks.value = [...stillFailed]
      } finally {
        if (seq === runSeq) processedCount.value = Math.min(totalCount.value, processedCount.value + chunk.length)
      }
    }
    if (seq === runSeq && props.open) linkStage.value = 'review'
  } finally {
    if (seq === runSeq) analyzingLinks.value = false
  }
}

function updateItemCategory(item: AiOrganizeSuggestion, newCatId: string) {
  item.categoryId = newCatId
  item.categoryName = categoryPathMap.value.get(newCatId) || ''
  item.isNewCategory = false
  item.newCategoryParentId = undefined
  item.changed = itemHasChanged(item)
}

function toggleLinkChecked(id: string, checked: boolean) {
  const next = new Set(checkedLinkIds.value)
  if (checked) next.add(id)
  else next.delete(id)
  checkedLinkIds.value = next
}

async function confirmApplyLinks() {
  if (applyingLinks.value || analyzingLinks.value) return
  const chosen = suggestions.value.filter(item => checkedLinkIds.value.has(item.id) && itemHasChanged(item))
  if (!chosen.length) {
    toast.warning('请先勾选至少一条要应用的书签变更。')
    return
  }

  const seq = ++runSeq
  const tenant = props.targetTenantId
  applyingLinks.value = true
  try {
    let totalUpdated = 0
    let totalCreatedCats = 0
    let totalSkipped = 0
    const changes: AiOrganizeChangeInput[] = chosen.map(item => ({
      id: item.id,
      title: applyFields.value.title ? item.title : item.currentTitle,
      description: applyFields.value.description ? item.description : item.currentDescription,
      tags: applyFields.value.tags ? item.tags : item.currentTags,
      categoryId: applyFields.value.category
        ? (item.isNewCategory ? undefined : item.categoryId || undefined)
        : item.currentCategoryId,
      newCategoryName: applyFields.value.category && item.isNewCategory ? item.categoryName : undefined,
      newCategoryParentId: applyFields.value.category && item.isNewCategory ? item.newCategoryParentId : undefined,
    }))
    let snapshotSaved = ''
    for (let i = 0; i < changes.length; i += 200) {
      const res = await applyAiOrganize(changes.slice(i, i + 200), tenant, i === 0 && autoSnapshot.value)
      if (seq !== runSeq || tenant !== props.targetTenantId) return
      totalUpdated += res.updated || 0
      totalCreatedCats += res.categoriesCreated || 0
      totalSkipped += res.skipped || 0
      if (res.snapshotFile) snapshotSaved = res.snapshotFile
    }
    const parts = [`已更新 ${totalUpdated} 条书签`]
    if (totalCreatedCats > 0) parts.push(`新建 ${totalCreatedCats} 个分类`)
    if (totalSkipped > 0) parts.push(`跳过 ${totalSkipped} 条`)
    const snapHint = snapshotSaved ? '（已自动留底快照，可在数据备份恢复）' : ''
    toast.success(`书签整理完成：${parts.join('，')}${snapHint}。`)
    emit('applied')
    emit('update:open', false)
  } catch (error: any) {
    if (seq === runSeq) toast.error(error?.response?.data?.message || '应用书签整理结果失败。')
  } finally {
    if (seq === runSeq) applyingLinks.value = false
  }
}

// ── Tab 3: AI Tag Normalizer (全站标签规范合并) ──
const tagStage = ref<'config' | 'running' | 'review'>('config')
const tagTotalCount = ref(0)
const tagGroups = ref<Array<AiTagMergeGroup & { _key: string }>>([])
const tagCheckedKeys = ref(new Set<string>())
const tagApplying = ref(false)
const tagError = ref('')

async function runTagPlan() {
  if (tagStage.value === 'running' || tagApplying.value) return
  if (!aiEnabled.value) {
    toast.warning('请先在「站点设置 → AI 助手」启用并配置 AI 接口。')
    return
  }
  const seq = ++runSeq
  const tenant = props.targetTenantId
  tagStage.value = 'running'
  tagError.value = ''
  tagGroups.value = []
  tagCheckedKeys.value = new Set()
  try {
    const res = await planAiTags(extraPrompt.value.trim() || undefined, tenant)
    if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
    tagTotalCount.value = res.totalTags || 0
    const keyed = (res.groups || []).map((g, idx) => ({ ...g, _key: `${g.target}-${idx}` }))
    tagGroups.value = keyed
    tagCheckedKeys.value = new Set(keyed.map(g => g._key))
    tagStage.value = 'review'
  } catch (error: any) {
    if (seq !== runSeq || !props.open) return
    tagError.value = error?.response?.data?.message || error?.message || '扫描全站标签失败。'
    tagStage.value = 'config'
  }
}

function toggleTagKey(key: string, checked: boolean) {
  const next = new Set(tagCheckedKeys.value)
  if (checked) next.add(key)
  else next.delete(key)
  tagCheckedKeys.value = next
}

async function confirmApplyTags() {
  if (tagApplying.value) return
  const chosen = tagGroups.value.filter(g => tagCheckedKeys.value.has(g._key) && g.target.trim())
  if (!chosen.length) {
    toast.warning('请先勾选至少一组要合并的标签。')
    return
  }
  const seq = ++runSeq
  const tenant = props.targetTenantId
  tagApplying.value = true
  try {
    const res = await applyAiTags(
      chosen.map(g => ({ target: g.target.trim(), sources: g.sources })),
      tenant,
    )
    if (seq !== runSeq || tenant !== props.targetTenantId) return
    toast.success(`标签规范合并完成：已更新 ${res.updated} 条书签。`)
    emit('applied')
    emit('update:open', false)
  } catch (error: any) {
    if (seq === runSeq) toast.error(error?.response?.data?.message || '合并标签失败。')
  } finally {
    if (seq === runSeq) tagApplying.value = false
  }
}

// ── Tab 0: AI Discover Popular Sites (发现热门站点，适合公共导航一键建站) ──
const DISCOVER_REGIONS: Array<{ value: AiDiscoverRegion; title: string; desc: string }> = [
  { value: 'cn_only', title: '纯国内直连', desc: '仅精选中国大陆可顺畅直连的主流站点，自动过滤墙外域名' },
  { value: 'global', title: '全球中英精选', desc: '兼顾国内外热门优质工具、开发文档与 AI 平台' },
  { value: 'overseas', title: '海外精选', desc: '聚焦国际主流开发、设计与 AI 前沿工具站' },
]
const DISCOVER_TOPICS = [
  '日常效率与办公',
  'AI 大模型与智能体',
  '编程开发与云服务',
  '设计与创意素材',
  '实用在线工具',
  '学习文档与知识库',
  '影音娱乐与资讯',
  '自建运维 / Homelab',
]
const discoverStage = ref<'config' | 'running' | 'review'>('config')
const discoverRegion = ref<AiDiscoverRegion>('cn_only')
const discoverTopics = ref<string[]>(['日常效率与办公', 'AI 大模型与智能体', '编程开发与云服务', '实用在线工具'])
const discoverCount = ref('20')
const discoverCountOptions = [
  { value: '15', label: '约 15 个站点（快速）' },
  { value: '20', label: '约 20 个站点（推荐）' },
  { value: '30', label: '约 30 个站点（丰富）' },
  { value: '45', label: '约 45 个站点（完整导航）' },
]
const discoverCategoryMode = ref<AiDiscoverCategoryMode>('auto_create')
const discoverVerifyReachable = ref(true)
const discoverSummary = ref('')
const discoverItems = ref<Array<AiDiscoverItem & { _key: string }>>([])
const discoverCheckedKeys = ref(new Set<string>())
const discoverFilteredBlocked = ref(0)
const discoverSkippedExisting = ref(0)
const discoverApplying = ref(false)
const discoverError = ref('')
const discoverEditingKey = ref('')

const discoverNewCategories = computed(() => {
  const names = new Set<string>()
  for (const item of discoverItems.value) {
    if (discoverCheckedKeys.value.has(item._key) && item.isNewCategory && item.categoryName) {
      const parentName = item.newCategoryParentId ? categoryPathMap.value.get(item.newCategoryParentId) : ''
      names.add(parentName ? `${parentName} / ${item.categoryName}` : item.categoryName)
    }
  }
  return [...names]
})

function toggleDiscoverTopic(topic: string) {
  if (discoverTopics.value.includes(topic)) {
    discoverTopics.value = discoverTopics.value.filter(t => t !== topic)
  } else {
    discoverTopics.value = [...discoverTopics.value, topic]
  }
}

function toggleDiscoverKey(key: string, checked: boolean) {
  const next = new Set(discoverCheckedKeys.value)
  if (checked) next.add(key)
  else next.delete(key)
  discoverCheckedKeys.value = next
}

async function runDiscoverPlan() {
  if (discoverStage.value === 'running' || discoverApplying.value) return
  if (!aiEnabled.value) {
    toast.warning('请先在「站点设置 → AI 助手」启用并配置 AI 接口。')
    return
  }
  if (!discoverTopics.value.length) {
    toast.warning('请至少选择一个主题方向。')
    return
  }
  const seq = ++runSeq
  const tenant = props.targetTenantId
  discoverStage.value = 'running'
  discoverError.value = ''
  discoverSummary.value = ''
  discoverItems.value = []
  discoverCheckedKeys.value = new Set()
  discoverFilteredBlocked.value = 0
  discoverSkippedExisting.value = 0
  discoverEditingKey.value = ''
  void ensureFontAwesome().catch(() => {})

  try {
    const res = await planAiDiscover(
      {
        region: discoverRegion.value,
        topics: discoverTopics.value,
        count: Number(discoverCount.value) || 20,
        categoryMode: visibleCategories.value.length ? discoverCategoryMode.value : 'auto_create',
        verifyReachable: discoverVerifyReachable.value,
        customPrompt: extraPrompt.value.trim() || undefined,
      },
      tenant,
    )
    if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
    discoverSummary.value = res.summary || ''
    discoverFilteredBlocked.value = res.filteredBlocked || 0
    discoverSkippedExisting.value = res.skippedExisting || 0
    const keyed = (res.items || []).map((item, idx) => ({ ...item, _key: `${item.url}-${idx}` }))
    discoverItems.value = keyed
    // 若开启了验活，默认仅勾选可达/未检项，跳过不可达项（用户仍可手动勾选）。
    discoverCheckedKeys.value = new Set(keyed.filter(i => i.reachStatus !== 'unreachable').map(i => i._key))
    discoverStage.value = 'review'
  } catch (error: any) {
    if (seq !== runSeq || !props.open) return
    discoverError.value = error?.response?.data?.message || error?.message || '收集热门站点失败，请重试。'
    discoverStage.value = 'config'
  }
}

async function confirmApplyDiscover() {
  if (discoverApplying.value) return
  const chosen = discoverItems.value.filter(i => discoverCheckedKeys.value.has(i._key))
  if (!chosen.length) {
    toast.warning('请先勾选至少一个要收录的站点。')
    return
  }
  const seq = ++runSeq
  const tenant = props.targetTenantId
  discoverApplying.value = true
  try {
    const payload: AiDiscoverApplyItem[] = chosen.map(item => ({
      title: item.title.trim(),
      url: item.url.trim(),
      description: item.description.trim(),
      tags: item.tags.trim(),
      categoryId: item.isNewCategory ? undefined : item.categoryId || undefined,
      newCategoryName: item.isNewCategory ? item.categoryName.trim() : undefined,
      newCategoryIcon: item.isNewCategory ? item.categoryIcon : undefined,
      newCategoryParentId: item.isNewCategory ? item.newCategoryParentId : undefined,
    }))
    const res = await applyAiDiscover(payload, tenant)
    if (seq !== runSeq || tenant !== props.targetTenantId) return
    const parts = [`已收录 ${res.created} 个站点`]
    if (res.categoriesCreated > 0) parts.push(`新建 ${res.categoriesCreated} 个分类`)
    if (res.skippedDuplicates > 0) parts.push(`跳过重复 ${res.skippedDuplicates} 个`)
    toast.success(`热门站点收录完成：${parts.join('，')}。`)
    emit('applied')
    emit('update:open', false)
  } catch (error: any) {
    if (seq === runSeq) toast.error(error?.response?.data?.message || '收录热门站点失败。')
  } finally {
    if (seq === runSeq) discoverApplying.value = false
  }
}

// ── Dialog lifecycle ──
const anyBusy = computed(
  () =>
    discoverStage.value === 'running' ||
    discoverApplying.value ||
    catStage.value === 'running' ||
    catApplying.value ||
    analyzingLinks.value ||
    applyingLinks.value ||
    tagStage.value === 'running' ||
    tagApplying.value,
)

async function checkAiConfig() {
  const seq = ++runSeq
  const tenant = props.targetTenantId
  aiChecked.value = false
  aiLoadError.value = ''
  try {
    const cfg = await getAiConfig(tenant)
    if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
    aiEnabled.value = Boolean(cfg.enabled && cfg.baseUrl && cfg.model)
    aiInherited.value = Boolean(cfg.inherited)
    aiModel.value = cfg.model || ''
    savedCustomPrompt.value = cfg.customPrompt || ''
  } catch (error: any) {
    if (seq !== runSeq || !props.open) return
    aiEnabled.value = false
    aiInherited.value = false
    aiLoadError.value = error?.response?.data?.message || '读取 AI 配置失败。'
  } finally {
    if (seq === runSeq) aiChecked.value = true
  }
}

function resetAll() {
  ++runSeq
  activeTab.value = props.initialMode || (allPropsLinks.value.length ? 'links' : 'discover')
  extraPrompt.value = ''

  discoverStage.value = 'config'
  discoverSummary.value = ''
  discoverItems.value = []
  discoverCheckedKeys.value = new Set()
  discoverFilteredBlocked.value = 0
  discoverSkippedExisting.value = 0
  discoverApplying.value = false
  discoverError.value = ''
  discoverEditingKey.value = ''

  catStage.value = 'config'
  catSummary.value = ''
  catActions.value = []
  catCheckedKeys.value = new Set()
  catApplying.value = false
  catError.value = ''

  linkStage.value = 'config'
  analyzingLinks.value = false
  stopRequested.value = false
  applyingLinks.value = false
  processedCount.value = 0
  totalCount.value = 0
  currentBatch.value = 0
  totalBatches.value = 0
  batchErrors.value = []
  failedChunks.value = []
  suggestions.value = []
  checkedLinkIds.value = new Set()
  editingRowId.value = ''

  if (props.initialScope === 'selected' && selectedVisibleLinks.value.length > 0) scope.value = 'selected'
  else if (missingMetaLinks.value.length > 0) scope.value = 'missing'
  else scope.value = 'all'

  tagStage.value = 'config'
  tagTotalCount.value = 0
  tagGroups.value = []
  tagCheckedKeys.value = new Set()
  tagApplying.value = false
  tagError.value = ''
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      resetAll()
      void checkAiConfig()
    } else {
      ++runSeq
      stopRequested.value = true
    }
  },
)

onBeforeUnmount(() => {
  ++runSeq
  stopRequested.value = true
})

function goToAiSettings() {
  emit('update:open', false)
  void router.push({ path: props.targetTenantId ? '/admin/public-site' : '/admin/site', query: { tab: 'ai' } })
}
</script>

<template>
  <UiDialog
    :open="open"
    title="AI 智能整理中心"
    description="自动重构分类层级、深度整理书签元信息、一键合并同义标签；所有变更预览确认后单事务原子生效。"
    max-width="900px"
    :prevent-close="anyBusy"
    @update:open="emit('update:open', $event)"
  >
    <div class="space-y-4">
      <UiAlert v-if="aiLoadError" variant="warning" :title="aiLoadError" />
      <UiAlert
        v-else-if="aiChecked && !aiEnabled"
        variant="warning"
        title="尚未启用 AI 智能整理服务"
        description="请先在「站点设置 → AI 助手」填入兼容 OpenAI 的接口地址、密钥与模型并开启开关。"
      >
        <template #action>
          <UiButton size="sm" variant="primary" @click="goToAiSettings">前往配置</UiButton>
        </template>
      </UiAlert>

      <!-- 模式切换 Tab -->
      <div
        role="tablist"
        aria-label="AI 整理模式"
        class="grid grid-cols-2 gap-1 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-1 sm:grid-cols-4"
      >
        <button
          type="button"
          role="tab"
          :disabled="anyBusy"
          :aria-selected="activeTab === 'discover'"
          :class="cn(
            'flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] text-[13px] font-medium transition-all disabled:cursor-not-allowed disabled:opacity-55',
            activeTab === 'discover'
              ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs'
              : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]',
          )"
          @click="activeTab = 'discover'"
        >
          <Compass class="size-4" aria-hidden="true" />
          <span>发现热门站点</span>
        </button>
        <button
          type="button"
          role="tab"
          :disabled="anyBusy"
          :aria-selected="activeTab === 'categories'"
          :class="cn(
            'flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] text-[13px] font-medium transition-all disabled:cursor-not-allowed disabled:opacity-55',
            activeTab === 'categories'
              ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs'
              : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]',
          )"
          @click="activeTab = 'categories'"
        >
          <FolderTree class="size-4" aria-hidden="true" />
          <span>自动整理分类</span>
        </button>
        <button
          type="button"
          role="tab"
          :disabled="anyBusy || !allPropsLinks.length"
          :aria-selected="activeTab === 'links'"
          :title="!allPropsLinks.length ? '请在「链接管理」页面且已有书签时使用书签深度整理' : undefined"
          :class="cn(
            'flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] text-[13px] font-medium transition-all disabled:cursor-not-allowed disabled:opacity-50',
            activeTab === 'links'
              ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs'
              : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]',
          )"
          @click="activeTab = 'links'"
        >
          <Link2 class="size-4" aria-hidden="true" />
          <span>书签深度整理</span>
        </button>
        <button
          type="button"
          role="tab"
          :disabled="anyBusy"
          :aria-selected="activeTab === 'tags'"
          :class="cn(
            'flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] text-[13px] font-medium transition-all disabled:cursor-not-allowed disabled:opacity-55',
            activeTab === 'tags'
              ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs'
              : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]',
          )"
          @click="activeTab = 'tags'"
        >
          <Tag class="size-4" aria-hidden="true" />
          <span>标签规范合并</span>
        </button>
      </div>

      <!-- 共享隐私与模型状态条 -->
      <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3.5 py-2 text-xs text-[var(--ui-text-muted)]">
        <span class="inline-flex items-center gap-1.5">
          <ShieldCheck class="size-4 shrink-0 text-[var(--ui-success)]" aria-hidden="true" />
          <span>
            <template v-if="targetTenantId">当前目标：<strong class="text-[var(--ui-accent)]">公共导航空间</strong> · </template>
            隐私保护：已排除 <strong class="text-[var(--ui-text)]">{{ localPrivateCategoryCount }}</strong> 个私密分类
            <template v-if="allPropsLinks.length">（<strong class="text-[var(--ui-text)]">{{ localPrivateLinkCount }}</strong> 条私密书签）</template>
            ，绝不外发。
          </span>
        </span>
        <div class="flex flex-wrap items-center gap-1.5">
          <UiBadge v-if="aiInherited" variant="success">复用超管 AI</UiBadge>
          <UiBadge v-if="savedCustomPrompt" variant="default" title="已在站点设置中配置默认整理偏好">已加载默认偏好</UiBadge>
          <UiBadge v-if="aiEnabled && aiModel" variant="accent">{{ aiModel }}</UiBadge>
        </div>
      </div>

      <!-- ════════════════════ TAB 0: 发现热门站点 ════════════════════ -->
      <template v-if="activeTab === 'discover'">
        <UiAlert v-if="discoverError" variant="danger" :title="discoverError" />

        <template v-if="discoverStage === 'config'">
          <fieldset class="space-y-2">
            <legend class="text-[13px] font-semibold text-[var(--ui-text)]">1. 选择网络与地区范围</legend>
            <div class="grid gap-2.5 sm:grid-cols-3">
              <label
                v-for="reg in DISCOVER_REGIONS"
                :key="reg.value"
                class="flex cursor-pointer flex-col gap-1 rounded-xl border p-3 transition-colors"
                :class="discoverRegion === reg.value ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]' : 'border-[var(--ui-border)] hover:bg-[var(--ui-subtle)]'"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="text-[13px] font-semibold text-[var(--ui-text)]">{{ reg.title }}</span>
                  <input v-model="discoverRegion" type="radio" :value="reg.value" class="accent-[var(--ui-accent)]" />
                </div>
                <span class="text-xs leading-relaxed text-[var(--ui-text-muted)]">{{ reg.desc }}</span>
              </label>
            </div>
          </fieldset>

          <fieldset class="space-y-2">
            <div class="flex items-center justify-between">
              <legend class="text-[13px] font-semibold text-[var(--ui-text)]">2. 选择收录主题方向</legend>
              <span class="text-xs text-[var(--ui-text-subtle)]">已选 {{ discoverTopics.length }} 项</span>
            </div>
            <div class="flex flex-wrap gap-2">
              <button
                v-for="topic in DISCOVER_TOPICS"
                :key="topic"
                type="button"
                class="inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors"
                :class="discoverTopics.includes(topic) ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]' : 'border-[var(--ui-border)] bg-[var(--ui-surface)] text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]'"
                @click="toggleDiscoverTopic(topic)"
              >
                <Check v-if="discoverTopics.includes(topic)" class="size-3.5" aria-hidden="true" />
                <span>{{ topic }}</span>
              </button>
            </div>
          </fieldset>

          <div class="grid gap-3 sm:grid-cols-2">
            <div class="grid gap-1.5">
              <label class="text-[13px] font-medium text-[var(--ui-text)]">期望收集数量</label>
              <UiSelect v-model="discoverCount" :options="discoverCountOptions" />
            </div>
            <div class="grid gap-1.5">
              <label class="text-[13px] font-medium text-[var(--ui-text)]">分类归属方式</label>
              <UiSelect
                v-model="discoverCategoryMode"
                :options="[
                  { value: 'auto_create', label: '自动规划分类并收录（复用已有 + 自动新建）' },
                  { value: 'existing_only', label: '仅收录到现有分类下' },
                ]"
                :disabled="!visibleCategories.length"
              />
            </div>
          </div>

          <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
            <UiCheckbox v-model="discoverVerifyReachable" />
            <span class="min-w-0">
              <span class="block text-[13px] font-medium text-[var(--ui-text)]">生成后自动检测站点可访问性</span>
              <span class="block text-xs text-[var(--ui-text-muted)]">由服务端并发探测推荐官网连通状态，自动取消勾选不可达或幻觉域名</span>
            </span>
          </label>

          <div class="grid gap-1.5">
            <label class="text-[13px] font-medium text-[var(--ui-text)]">补充筛选要求（可选）</label>
            <UiInput
              v-model="extraPrompt"
              :maxlength="300"
              placeholder="例如：面向大众访客的免费无广告效率站、不要套壳导航站、优先官方大厂产品。"
            />
          </div>
        </template>

        <div v-else-if="discoverStage === 'running'" class="flex flex-col items-center justify-center gap-3 py-10 text-center">
          <UiSpinner />
          <p class="text-sm font-medium text-[var(--ui-text)]">
            AI 正在收集{{ discoverRegion === 'cn_only' ? '纯国内直连' : discoverRegion === 'overseas' ? '海外精选' : '全球热门' }}优质站点并规划分类…
          </p>
          <p class="text-xs text-[var(--ui-text-muted)]">
            {{ discoverVerifyReachable ? '同时会去重站内已有域名并逐一检测官网连通性，请稍候。' : '正在自动去重站内已有域名并分配分类与标签。' }}
          </p>
        </div>

        <template v-else>
          <div v-if="discoverSummary" class="flex items-start gap-2.5 rounded-xl border border-[color-mix(in_srgb,var(--ui-accent)_30%,var(--ui-border))] bg-[var(--ui-accent-soft)] px-3.5 py-2.5 text-xs text-[var(--ui-text)]">
            <Sparkles class="mt-0.5 size-4 shrink-0 text-[var(--ui-accent)]" aria-hidden="true" />
            <span><strong>AI 策展摘要：</strong>{{ discoverSummary }}</span>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
            <div class="flex flex-wrap items-center gap-2 text-[var(--ui-text-muted)]">
              <span>精选 <strong class="text-[var(--ui-text)]">{{ discoverItems.length }}</strong> 个新站</span>
              <span v-if="discoverFilteredBlocked > 0">· 已拦截 <strong class="text-[var(--ui-warning)]">{{ discoverFilteredBlocked }}</strong> 个境外受限站</span>
              <span v-if="discoverSkippedExisting > 0">· 已去重 <strong>{{ discoverSkippedExisting }}</strong> 个已有站</span>
              <span>· 已勾选 <strong class="text-[var(--ui-accent)]">{{ discoverCheckedKeys.size }}</strong> 个</span>
            </div>
            <div v-if="discoverItems.length" class="flex items-center gap-2">
              <button type="button" class="cursor-pointer text-[var(--ui-accent)] hover:underline" @click="discoverCheckedKeys = new Set(discoverItems.map(i => i._key))">全选</button>
              <button type="button" class="cursor-pointer text-[var(--ui-text-muted)] hover:underline" @click="discoverCheckedKeys = new Set()">清空</button>
            </div>
          </div>

          <div
            v-if="discoverNewCategories.length"
            class="flex flex-wrap items-center gap-1.5 rounded-xl border border-[color-mix(in_srgb,var(--ui-accent)_30%,var(--ui-border))] bg-[var(--ui-accent-soft)] px-3 py-2 text-xs text-[var(--ui-accent)]"
          >
            <FolderPlus class="size-4 shrink-0" aria-hidden="true" />
            <span class="font-medium">收录时将自动新建分类：</span>
            <UiBadge v-for="name in discoverNewCategories" :key="name" variant="accent">{{ name }}</UiBadge>
          </div>

          <div v-if="!discoverItems.length" class="rounded-xl border border-[var(--ui-border)] py-6">
            <UiEmpty title="未生成可收录的新站点" description="推荐站点可能均已在站内存在或被地区规则过滤，可调整主题方向后重试。" />
          </div>

          <div v-else class="max-h-[410px] divide-y divide-[var(--ui-border)] overflow-y-auto rounded-xl border border-[var(--ui-border)]">
            <div v-for="item in discoverItems" :key="item._key" class="flex items-start gap-3 p-3 text-xs hover:bg-[var(--ui-subtle)]/60">
              <div class="pt-0.5">
                <UiCheckbox :model-value="discoverCheckedKeys.has(item._key)" @update:model-value="toggleDiscoverKey(item._key, $event)" />
              </div>
              <div class="min-w-0 flex-1 space-y-1.5">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex min-w-0 flex-wrap items-center gap-1.5">
                    <span class="font-semibold text-[var(--ui-text)]">{{ item.title }}</span>
                    <UiBadge :variant="item.isNewCategory ? 'accent' : 'default'">
                      <i v-if="item.isNewCategory && item.categoryIcon" :class="[normalizeFaClass(item.categoryIcon), 'mr-1']" aria-hidden="true" />
                      {{ item.isNewCategory ? `新建：${item.categoryName}` : item.categoryName }}
                    </UiBadge>
                    <UiBadge v-if="item.reachStatus === 'ok'" variant="success" dot>可达</UiBadge>
                    <UiBadge v-else-if="item.reachStatus === 'unreachable'" variant="danger" dot>检测不可达</UiBadge>
                  </div>
                  <button
                    type="button"
                    class="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium text-[var(--ui-accent)] hover:bg-[var(--ui-accent-soft)]"
                    @click="discoverEditingKey = discoverEditingKey === item._key ? '' : item._key"
                  >
                    <Pencil class="size-3" aria-hidden="true" />{{ discoverEditingKey === item._key ? '完成' : '微调' }}
                  </button>
                </div>

                <div v-if="discoverEditingKey === item._key" class="grid gap-2 rounded-lg border border-[var(--ui-border)] bg-[var(--ui-surface)] p-2.5 sm:grid-cols-2">
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">标题</span>
                    <UiInput v-model="item.title" size="sm" />
                  </div>
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">网址</span>
                    <UiInput v-model="item.url" size="sm" />
                  </div>
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">标签</span>
                    <UiInput v-model="item.tags" size="sm" />
                  </div>
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">简介</span>
                    <UiInput v-model="item.description" size="sm" />
                  </div>
                </div>

                <template v-else>
                  <a
                    :href="item.url"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="inline-flex items-center gap-1 break-all font-mono text-[11px] text-[var(--ui-accent-ink)] hover:underline"
                  >
                    <span>{{ item.url }}</span>
                    <ExternalLink class="size-3 shrink-0" aria-hidden="true" />
                  </a>
                  <p v-if="item.description" class="text-[var(--ui-text-muted)]">{{ item.description }}</p>
                  <div v-if="item.tags" class="flex flex-wrap items-center gap-1">
                    <UiBadge v-for="t in item.tags.split(',').filter(Boolean)" :key="t" variant="outline">#{{ t }}</UiBadge>
                  </div>
                </template>
              </div>
            </div>
          </div>
        </template>
      </template>

      <!-- ════════════════════ TAB 1: 自动整理分类 ════════════════════ -->
      <template v-else-if="activeTab === 'categories'">
        <UiAlert v-if="catError" variant="danger" :title="catError" />

        <template v-if="catStage === 'config'">
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
              <UiCheckbox v-model="catOptions.buildHierarchy" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium text-[var(--ui-text)]">自动组建一二级层级</span>
                <span class="block text-xs text-[var(--ui-text-muted)]">把零散一级分类归拢到清晰的父分类下（严格最多两级）</span>
              </span>
            </label>
            <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
              <UiCheckbox v-model="catOptions.mergeDuplicates" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium text-[var(--ui-text)]">合并重复 / 过碎分类</span>
                <span class="block text-xs text-[var(--ui-text-muted)]">合并语义重叠或仅有 1-2 条书签的分类，书签自动无损迁移</span>
              </span>
            </label>
            <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
              <UiCheckbox v-model="catOptions.optimizeNamesAndIcons" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium text-[var(--ui-text)]">规范命名 + 自动配图标</span>
                <span class="block text-xs text-[var(--ui-text-muted)]">统一分类命名风格，并从内置图标库自动搭配图标与简短说明</span>
              </span>
            </label>
            <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
              <UiCheckbox v-model="catOptions.reorderByUsage" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium text-[var(--ui-text)]">按访问热度与场景重排</span>
                <span class="block text-xs text-[var(--ui-text-muted)]">结合点击热度，按日常高频 → 工作开发 → 自建工具逻辑排序</span>
              </span>
            </label>
            <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
              <UiCheckbox v-model="catOptions.cleanEmpty" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium text-[var(--ui-text)]">清理空分类（进回收站）</span>
                <span class="block text-xs text-[var(--ui-text-muted)]">零书签空分类移入回收站，30 天内可随时还原</span>
              </span>
            </label>
            <div class="flex flex-col justify-center gap-1.5 rounded-xl border border-[var(--ui-border)] p-3">
              <label class="text-[13px] font-medium text-[var(--ui-text)]">期望一级分类数量上限</label>
              <UiSelect v-model="maxRootModel" :options="maxRootSelectOptions" />
            </div>
          </div>

          <div class="grid gap-1.5">
            <label class="text-[13px] font-medium text-[var(--ui-text)]">本次额外整理指令（可选）</label>
            <UiInput
              v-model="extraPrompt"
              :maxlength="300"
              placeholder="例如：把 PVE / OpenWrt / Docker 归到「自建服务」下；保留「常用导航」置顶。"
            />
          </div>
        </template>

        <div v-else-if="catStage === 'running'" class="flex flex-col items-center justify-center gap-3 py-10 text-center">
          <UiSpinner />
          <p class="text-sm font-medium text-[var(--ui-text)]">AI 正在分析 {{ visibleCategories.length }} 个分类结构与书签分布…</p>
          <p class="text-xs text-[var(--ui-text-muted)]">正在规划层级合并、命名图标与排序方案，通常耗时 5～20 秒。</p>
        </div>

        <template v-else>
          <div v-if="catSummary" class="flex items-start gap-2.5 rounded-xl border border-[color-mix(in_srgb,var(--ui-accent)_30%,var(--ui-border))] bg-[var(--ui-accent-soft)] px-3.5 py-2.5 text-xs text-[var(--ui-text)]">
            <Sparkles class="mt-0.5 size-4 shrink-0 text-[var(--ui-accent)]" aria-hidden="true" />
            <span><strong>AI 规划摘要：</strong>{{ catSummary }}</span>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span class="text-[var(--ui-text-muted)]">
              共生成 <strong class="text-[var(--ui-text)]">{{ catActions.length }}</strong> 条调整动作，已勾选
              <strong class="text-[var(--ui-accent)]">{{ catCheckedKeys.size }}</strong> 条
            </span>
            <div class="flex items-center gap-2">
              <button type="button" class="cursor-pointer text-[var(--ui-accent)] hover:underline" @click="catCheckedKeys = new Set(catActions.map(a => a._key))">全选</button>
              <button type="button" class="cursor-pointer text-[var(--ui-text-muted)] hover:underline" @click="catCheckedKeys = new Set()">清空</button>
            </div>
          </div>

          <div v-if="!catActions.length" class="rounded-xl border border-[var(--ui-border)] py-6">
            <UiEmpty title="当前分类结构已很清晰" description="AI 未发现必须重构的问题，你可以补充自定义要求后重新分析。" />
          </div>

          <div v-else class="max-h-[420px] divide-y divide-[var(--ui-border)] overflow-y-auto rounded-xl border border-[var(--ui-border)]">
            <div v-for="act in catActions" :key="act._key" class="flex items-start gap-3 p-3 text-xs hover:bg-[var(--ui-subtle)]/60">
              <div class="pt-0.5">
                <UiCheckbox :model-value="catCheckedKeys.has(act._key)" @update:model-value="toggleCatKey(act._key, $event)" />
              </div>
              <div class="min-w-0 flex-1 space-y-1.5">
                <div class="flex flex-wrap items-center gap-2">
                  <UiBadge :variant="ACTION_META[act.action]?.variant || 'default'">{{ ACTION_META[act.action]?.label || act.action }}</UiBadge>

                  <template v-if="act.action === 'create'">
                    <i v-if="act.icon" :class="[normalizeFaClass(act.icon), 'text-[var(--ui-accent)]']" aria-hidden="true" />
                    <UiInput v-model="act.name" size="sm" class="h-7 w-44 text-xs" aria-label="新建分类名" />
                    <span v-if="act.targetParentName" class="text-[var(--ui-text-muted)]">作为「{{ act.targetParentName }}」的二级子分类</span>
                    <span v-else class="text-[var(--ui-text-muted)]">一级分类</span>
                  </template>

                  <template v-else-if="act.action === 'rename'">
                    <span class="text-[var(--ui-text-muted)] line-through">{{ act.categoryName }}</span>
                    <ArrowRight class="size-3 text-[var(--ui-text-subtle)]" aria-hidden="true" />
                    <i v-if="act.icon" :class="[normalizeFaClass(act.icon), 'text-[var(--ui-accent)]']" aria-hidden="true" />
                    <UiInput v-model="act.name" size="sm" class="h-7 w-44 text-xs" aria-label="调整后分类名" />
                  </template>

                  <template v-else-if="act.action === 'reparent'">
                    <strong class="text-[var(--ui-text)]">{{ act.categoryName }}</strong>
                    <ArrowRight class="size-3 text-[var(--ui-text-subtle)]" aria-hidden="true" />
                    <span class="font-medium text-[var(--ui-accent)]">
                      {{ act.targetParentName ? `归入「${act.targetParentName}」下成为二级分类` : '提升为一级分类' }}
                    </span>
                  </template>

                  <template v-else-if="act.action === 'merge'">
                    <strong class="text-[var(--ui-text)]">{{ act.categoryName }}</strong>
                    <ArrowRight class="size-3 text-[var(--ui-text-subtle)]" aria-hidden="true" />
                    <strong class="text-[var(--ui-warning)]">合并入「{{ act.targetCategoryName }}」</strong>
                  </template>

                  <template v-else-if="act.action === 'reorder'">
                    <strong class="text-[var(--ui-text)]">{{ act.categoryName }}</strong>
                    <span class="text-[var(--ui-text-muted)]">排序值调整为 <strong class="tabular-nums text-[var(--ui-text)]">{{ act.sortOrder }}</strong></span>
                  </template>

                  <template v-else-if="act.action === 'delete_empty'">
                    <strong class="text-[var(--ui-danger)]">{{ act.categoryName }}</strong>
                    <span class="text-[var(--ui-text-muted)]">移入回收站（30 天可还原）</span>
                  </template>
                </div>

                <p v-if="act.description" class="text-[11px] text-[var(--ui-text-muted)]">说明：{{ act.description }}</p>
                <p v-if="act.reason" class="text-[11px] text-[var(--ui-text-subtle)]">理由：{{ act.reason }}</p>
              </div>
            </div>
          </div>
        </template>
      </template>

      <!-- ════════════════════ TAB 2: 书签深度整理 2.0 ════════════════════ -->
      <template v-else-if="activeTab === 'links'">
        <template v-if="linkStage === 'config'">
          <fieldset class="space-y-2">
            <legend class="text-[13px] font-semibold text-[var(--ui-text)]">1. 选择整理范围</legend>
            <div class="grid gap-2.5 sm:grid-cols-3">
              <label
                class="flex cursor-pointer flex-col gap-1 rounded-xl border p-3 transition-colors"
                :class="scope === 'missing' ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]' : 'border-[var(--ui-border)] hover:bg-[var(--ui-subtle)]'"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="text-[13px] font-semibold text-[var(--ui-text)]">缺简介 / 无标签</span>
                  <input v-model="scope" type="radio" value="missing" class="accent-[var(--ui-accent)]" />
                </div>
                <span class="text-xs text-[var(--ui-text-muted)]">仅补齐信息不完整的书签，省 Token</span>
                <span class="mt-1 text-xs font-medium tabular-nums text-[var(--ui-accent)]">{{ missingMetaLinks.length }} 条</span>
              </label>

              <label
                class="flex cursor-pointer flex-col gap-1 rounded-xl border p-3 transition-colors"
                :class="scope === 'all' ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]' : 'border-[var(--ui-border)] hover:bg-[var(--ui-subtle)]'"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="text-[13px] font-semibold text-[var(--ui-text)]">整站全部非私密</span>
                  <input v-model="scope" type="radio" value="all" class="accent-[var(--ui-accent)]" />
                </div>
                <span class="text-xs text-[var(--ui-text-muted)]">全面体检、统一标签并精准归类</span>
                <span class="mt-1 text-xs font-medium tabular-nums text-[var(--ui-accent)]">{{ visibleLinks.length }} 条</span>
              </label>

              <label
                class="flex flex-col gap-1 rounded-xl border p-3 transition-colors"
                :class="[
                  selectedVisibleLinks.length ? 'cursor-pointer' : 'cursor-not-allowed opacity-55',
                  scope === 'selected' ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]' : 'border-[var(--ui-border)] hover:bg-[var(--ui-subtle)]',
                ]"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="text-[13px] font-semibold text-[var(--ui-text)]">仅当前已勾选</span>
                  <input v-model="scope" type="radio" value="selected" :disabled="!selectedVisibleLinks.length" class="accent-[var(--ui-accent)]" />
                </div>
                <span class="text-xs text-[var(--ui-text-muted)]">精准整理列表中勾选的书签</span>
                <span class="mt-1 text-xs font-medium tabular-nums text-[var(--ui-accent)]">{{ selectedVisibleLinks.length }} 条</span>
              </label>
            </div>
          </fieldset>

          <fieldset class="space-y-2">
            <legend class="text-[13px] font-semibold text-[var(--ui-text)]">2. 选择整理策略</legend>
            <div class="grid gap-2.5 sm:grid-cols-2">
              <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
                <UiCheckbox v-model="linkOptions.cleanTitle" />
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">清理冗余标题</span>
                  <span class="block text-xs text-[var(--ui-text-muted)]">去掉「 - 官方网站 | xxx」等营销后缀</span>
                </span>
              </label>
              <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
                <UiCheckbox v-model="linkOptions.fillDescription" />
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">补齐精炼中文简介</span>
                  <span class="block text-xs text-[var(--ui-text-muted)]">简明说明站点用途（≤ 50 字）</span>
                </span>
              </label>
              <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
                <UiCheckbox v-model="linkOptions.fillTags" />
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">统一规范标签（1-3 个）</span>
                  <span class="block text-xs text-[var(--ui-text-muted)]">自动感知并复用站内高频标签，避免碎片化</span>
                </span>
              </label>
              <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
                <UiCheckbox v-model="linkOptions.recategorize" />
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">智能归类（含二级子分类）</span>
                  <span class="block text-xs text-[var(--ui-text-muted)]">按完整「一级 / 二级」路径精准推荐归属</span>
                </span>
              </label>
              <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
                <UiCheckbox v-model="linkOptions.allowNewCategories" :disabled="!linkOptions.recategorize" />
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">允许建议新建一/二级分类</span>
                  <span class="block text-xs text-[var(--ui-text-muted)]">跨批次自动共享新分类，彻底不分裂</span>
                </span>
              </label>
              <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)]">
                <UiCheckbox v-model="linkOptions.fetchMeta" />
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">抓取真实网页标题/简介再分析</span>
                  <span class="block text-xs text-[var(--ui-text-muted)]">对缺简介/裸域名先抓网页，避免 AI 瞎猜（略慢）</span>
                </span>
              </label>
              <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-[var(--ui-border)] p-3 hover:bg-[var(--ui-subtle)] sm:col-span-2">
                <UiCheckbox v-model="linkOptions.onlyMissingMeta" />
                <span class="min-w-0">
                  <span class="block text-[13px] font-medium text-[var(--ui-text)]">仅补空项（保留已手写的简介与标签）</span>
                  <span class="block text-xs text-[var(--ui-text-muted)]">取消勾选则会重写已有简介与标签</span>
                </span>
              </label>
            </div>
          </fieldset>

          <div class="grid gap-1.5">
            <label class="text-[13px] font-medium text-[var(--ui-text)]">本次额外整理指令（可选）</label>
            <UiInput v-model="extraPrompt" :maxlength="300" placeholder="例如：全部优先归入现有分类，不要新建分类；技术标签保留英文。" />
          </div>
        </template>

        <div v-else-if="linkStage === 'running'" class="space-y-4 py-6">
          <div class="flex items-center justify-between gap-3">
            <div class="flex items-center gap-2.5">
              <UiSpinner />
              <div>
                <p class="text-sm font-semibold text-[var(--ui-text)]">
                  正在分析第 {{ currentBatch }} / {{ totalBatches }} 批（跨批共享分类记忆，失败自动拆批重试）
                </p>
                <p class="text-xs text-[var(--ui-text-muted)]">已处理 {{ processedCount }} / {{ totalCount }} 条，已生成 {{ changedLinkItems.length }} 条建议变更</p>
              </div>
            </div>
            <UiButton variant="outline" size="sm" :disabled="stopRequested" @click="stopRequested = true">
              <Square class="size-3.5" aria-hidden="true" />{{ stopRequested ? '正在停止…' : '停止并预览' }}
            </UiButton>
          </div>
          <div class="h-2.5 w-full overflow-hidden rounded-full bg-[var(--ui-subtle)]">
            <div class="h-full rounded-full bg-[var(--ui-accent)] transition-all duration-300" :style="{ width: `${progressPercent}%` }" />
          </div>
        </div>

        <template v-else>
          <UiAlert
            v-if="batchErrors.length"
            variant="warning"
            :title="`有 ${batchErrors.length} 个批次分析失败（已保留其余成功结果）`"
            :description="batchErrors.slice(0, 3).join('；')"
          >
            <template v-if="failedChunks.length" #action>
              <UiButton size="sm" variant="primary" @click="retryFailedLinkBatches">
                重试失败批次（{{ failedChunks.reduce((s, c) => s + c.length, 0) }} 条）
              </UiButton>
            </template>
          </UiAlert>

          <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2 text-xs">
            <div class="flex flex-wrap items-center gap-1.5">
              <button
                v-for="tab in ([
                  { id: 'changed', label: `全部变更 (${changedLinkItems.length})` },
                  { id: 'recat', label: '移动分类' },
                  { id: 'newcat', label: '新建分类' },
                  { id: 'title', label: '改标题' },
                  { id: 'meta', label: '补简介/标签' },
                  { id: 'all', label: `全部 (${suggestions.length})` },
                ] as const)"
                :key="tab.id"
                type="button"
                class="cursor-pointer rounded-md px-2 py-1 transition-colors"
                :class="linkFilter === tab.id ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs' : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]'"
                @click="linkFilter = tab.id"
              >{{ tab.label }}</button>
            </div>
            <div class="flex items-center gap-2">
              <button type="button" class="cursor-pointer text-[var(--ui-accent)] hover:underline" @click="checkedLinkIds = new Set(changedLinkItems.map(i => i.id))">全选变更</button>
              <button type="button" class="cursor-pointer text-[var(--ui-text-muted)] hover:underline" @click="checkedLinkIds = new Set()">清空</button>
            </div>
          </div>

          <!-- 分字段应用开关 -->
          <div class="flex flex-wrap items-center gap-4 rounded-xl border border-[var(--ui-border)] px-3.5 py-2 text-xs">
            <span class="font-medium text-[var(--ui-text-muted)]">应用维度：</span>
            <label class="inline-flex cursor-pointer items-center gap-1.5"><UiCheckbox v-model="applyFields.title" /><span>标题</span></label>
            <label class="inline-flex cursor-pointer items-center gap-1.5"><UiCheckbox v-model="applyFields.description" /><span>简介</span></label>
            <label class="inline-flex cursor-pointer items-center gap-1.5"><UiCheckbox v-model="applyFields.tags" /><span>标签</span></label>
            <label class="inline-flex cursor-pointer items-center gap-1.5"><UiCheckbox v-model="applyFields.category" /><span>分类调整</span></label>
            <span class="ml-auto text-[var(--ui-text-subtle)]">已勾选 <strong class="text-[var(--ui-accent)]">{{ checkedLinkIds.size }}</strong> 条</span>
          </div>

          <div
            v-if="applyFields.category && newCategoryLabels.length"
            class="flex flex-wrap items-center gap-1.5 rounded-xl border border-[color-mix(in_srgb,var(--ui-accent)_30%,var(--ui-border))] bg-[var(--ui-accent-soft)] px-3 py-2 text-xs text-[var(--ui-accent)]"
          >
            <FolderPlus class="size-4 shrink-0" aria-hidden="true" />
            <span class="font-medium">应用时将自动新建分类：</span>
            <UiBadge v-for="name in newCategoryLabels" :key="name" variant="accent">{{ name }}</UiBadge>
          </div>

          <div v-if="!filteredLinkItems.length" class="rounded-xl border border-[var(--ui-border)] py-6">
            <UiEmpty title="当前筛选下无变更项" description="可以切换筛选标签查看全部结果，或调整整理策略重新分析。" />
          </div>

          <div v-else class="max-h-[400px] divide-y divide-[var(--ui-border)] overflow-y-auto rounded-xl border border-[var(--ui-border)]">
            <div v-for="item in filteredLinkItems" :key="item.id" class="flex items-start gap-3 p-3 text-xs hover:bg-[var(--ui-subtle)]/60">
              <div class="pt-0.5">
                <UiCheckbox
                  :model-value="checkedLinkIds.has(item.id)"
                  :disabled="!itemHasChanged(item)"
                  @update:model-value="toggleLinkChecked(item.id, $event)"
                />
              </div>
              <div class="min-w-0 flex-1 space-y-1.5">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex min-w-0 flex-wrap items-center gap-1.5">
                    <span class="truncate font-semibold text-[var(--ui-text)]">{{ item.title }}</span>
                    <span v-if="item.title !== item.currentTitle" class="text-[11px] text-[var(--ui-text-subtle)] line-through">{{ item.currentTitle }}</span>
                    <UiBadge v-if="!itemHasChanged(item)" variant="default">无变更</UiBadge>
                  </div>
                  <button
                    type="button"
                    class="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium text-[var(--ui-accent)] hover:bg-[var(--ui-accent-soft)]"
                    @click="editingRowId = editingRowId === item.id ? '' : item.id"
                  >
                    <Pencil class="size-3" aria-hidden="true" />{{ editingRowId === item.id ? '完成微调' : '微调' }}
                  </button>
                </div>

                <!-- 行内微调表单 -->
                <div v-if="editingRowId === item.id" class="grid gap-2 rounded-lg border border-[var(--ui-border)] bg-[var(--ui-surface)] p-2.5 sm:grid-cols-2">
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">标题</span>
                    <UiInput v-model="item.title" size="sm" @update:model-value="item.changed = itemHasChanged(item)" />
                  </div>
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">目标分类</span>
                    <UiSelect :model-value="item.categoryId" :options="categorySelectOptions" placeholder="保持新建/原分类" @update:model-value="updateItemCategory(item, $event)" />
                  </div>
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">标签（逗号分隔）</span>
                    <UiInput v-model="item.tags" size="sm" @update:model-value="item.changed = itemHasChanged(item)" />
                  </div>
                  <div class="grid gap-1">
                    <span class="text-[11px] text-[var(--ui-text-subtle)]">简介</span>
                    <UiInput v-model="item.description" size="sm" @update:model-value="item.changed = itemHasChanged(item)" />
                  </div>
                </div>

                <template v-else>
                  <p class="truncate font-mono text-[11px] text-[var(--ui-text-subtle)]">{{ item.url }}</p>
                  <div v-if="item.isNewCategory || item.categoryId !== item.currentCategoryId" class="flex flex-wrap items-center gap-1.5">
                    <span class="text-[var(--ui-text-muted)]">分类：</span>
                    <UiBadge variant="default">{{ item.currentCategoryName || '未分类' }}</UiBadge>
                    <ArrowRight class="size-3 text-[var(--ui-text-subtle)]" aria-hidden="true" />
                    <UiBadge :variant="item.isNewCategory ? 'accent' : 'success'">
                      {{ item.isNewCategory ? `新建：${item.newCategoryParentId ? `${categoryPathMap.get(item.newCategoryParentId) || ''} / ` : ''}${item.categoryName}` : item.categoryName }}
                    </UiBadge>
                  </div>
                  <div v-if="item.description !== item.currentDescription" class="text-[var(--ui-text-muted)]">
                    简介：<span class="text-[var(--ui-text)]">{{ item.description || '（清空）' }}</span>
                  </div>
                  <div v-if="item.tags !== item.currentTags" class="text-[var(--ui-text-muted)]">
                    标签：<span class="text-[var(--ui-text)]">{{ item.tags || '（清空）' }}</span>
                  </div>
                </template>
                <p v-if="item.reason" class="text-[11px] text-[var(--ui-accent)]">理由：{{ item.reason }}</p>
              </div>
            </div>
          </div>
        </template>
      </template>

      <!-- ════════════════════ TAB 3: 全站标签规范合并 ════════════════════ -->
      <template v-else>
        <UiAlert v-if="tagError" variant="danger" :title="tagError" />

        <template v-if="tagStage === 'config'">
          <div class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 space-y-3">
            <p class="text-[13px] font-medium text-[var(--ui-text)]">一键扫描并合并全站同义 / 中英混用 / 大小写分裂的标签</p>
            <p class="text-xs leading-relaxed text-[var(--ui-text-muted)]">
              只需 1 次轻量请求，AI 会通览全部非私密书签的唯一标签，识别如「VPS主机 / 云服务器 → VPS」「AI助手 / AI工具 → AI」之类的重复写法，并统计真实受影响书签数。
            </p>
            <div class="grid gap-1.5 pt-1">
              <label class="text-[13px] font-medium text-[var(--ui-text)]">本次额外规则（可选）</label>
              <UiInput v-model="extraPrompt" :maxlength="300" placeholder="例如：技术术语统一保留英文大写缩写（VPS / PVE / DNS / API）。" />
            </div>
          </div>
        </template>

        <div v-else-if="tagStage === 'running'" class="flex flex-col items-center justify-center gap-3 py-10 text-center">
          <UiSpinner />
          <p class="text-sm font-medium text-[var(--ui-text)]">AI 正在扫描全站标签词表…</p>
        </div>

        <template v-else>
          <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span class="text-[var(--ui-text-muted)]">
              共扫描 <strong class="text-[var(--ui-text)]">{{ tagTotalCount }}</strong> 个唯一标签，发现
              <strong class="text-[var(--ui-accent)]">{{ tagGroups.length }}</strong> 组可合并同义标签
            </span>
            <div v-if="tagGroups.length" class="flex items-center gap-2">
              <button type="button" class="cursor-pointer text-[var(--ui-accent)] hover:underline" @click="tagCheckedKeys = new Set(tagGroups.map(g => g._key))">全选</button>
              <button type="button" class="cursor-pointer text-[var(--ui-text-muted)] hover:underline" @click="tagCheckedKeys = new Set()">清空</button>
            </div>
          </div>

          <div v-if="!tagGroups.length" class="rounded-xl border border-[var(--ui-border)] py-6">
            <UiEmpty title="全站标签已很规范" description="AI 未发现明显的同义或重复标签。" />
          </div>

          <div v-else class="max-h-[400px] divide-y divide-[var(--ui-border)] overflow-y-auto rounded-xl border border-[var(--ui-border)]">
            <div v-for="group in tagGroups" :key="group._key" class="flex items-start gap-3 p-3 text-xs hover:bg-[var(--ui-subtle)]/60">
              <div class="pt-1">
                <UiCheckbox :model-value="tagCheckedKeys.has(group._key)" @update:model-value="toggleTagKey(group._key, $event)" />
              </div>
              <div class="min-w-0 flex-1 space-y-1.5">
                <div class="flex flex-wrap items-center gap-2">
                  <UiBadge v-for="src in group.sources" :key="src" variant="default">#{{ src }}</UiBadge>
                  <ArrowRight class="size-3.5 text-[var(--ui-text-subtle)]" aria-hidden="true" />
                  <UiInput v-model="group.target" size="sm" class="h-7 w-36 text-xs font-semibold" aria-label="目标标准标签" />
                  <UiBadge variant="accent" class="tabular-nums">影响 {{ group.affectedLinks }} 条</UiBadge>
                </div>
                <p v-if="group.reason" class="text-[11px] text-[var(--ui-text-subtle)]">理由：{{ group.reason }}</p>
              </div>
            </div>
          </div>
        </template>
      </template>
    </div>

    <template #footer>
      <!-- Tab 0 footer -->
      <template v-if="activeTab === 'discover'">
        <template v-if="discoverStage === 'config'">
          <UiButton variant="outline" @click="emit('update:open', false)">取消</UiButton>
          <UiButton variant="primary" :disabled="!aiEnabled || !discoverTopics.length" @click="runDiscoverPlan">
            <Compass class="size-4" aria-hidden="true" />开始收集热门站点
          </UiButton>
        </template>
        <template v-else-if="discoverStage === 'review'">
          <UiButton variant="outline" :disabled="discoverApplying" @click="discoverStage = 'config'">重新筛选</UiButton>
          <UiButton variant="primary" :loading="discoverApplying" :disabled="!discoverCheckedKeys.size" @click="confirmApplyDiscover">
            <Check v-if="!discoverApplying" class="size-4" aria-hidden="true" />一键收录已勾选（{{ discoverCheckedKeys.size }}）
          </UiButton>
        </template>
      </template>

      <!-- Tab 1 footer -->
      <template v-else-if="activeTab === 'categories'">
        <template v-if="catStage === 'config'">
          <UiButton variant="outline" @click="emit('update:open', false)">取消</UiButton>
          <UiButton variant="primary" :disabled="!aiEnabled || !hasAnyCatOption || !visibleCategories.length" @click="runCategoryPlan">
            <Wand2 class="size-4" aria-hidden="true" />生成分类整理方案
          </UiButton>
        </template>
        <template v-else-if="catStage === 'review'">
          <label class="mr-auto inline-flex cursor-pointer items-center gap-1.5 text-xs text-[var(--ui-text-muted)]">
            <UiCheckbox v-model="autoSnapshot" :disabled="catApplying" />
            <span>应用前自动保存快照（可一键回滚）</span>
          </label>
          <UiButton variant="outline" :disabled="catApplying" @click="catStage = 'config'">重新配置</UiButton>
          <UiButton variant="primary" :loading="catApplying" :disabled="!catCheckedKeys.size" @click="confirmApplyCategories">
            <Check v-if="!catApplying" class="size-4" aria-hidden="true" />应用已勾选调整（{{ catCheckedKeys.size }}）
          </UiButton>
        </template>
      </template>

      <!-- Tab 2 footer -->
      <template v-else-if="activeTab === 'links'">
        <template v-if="linkStage === 'config'">
          <UiButton variant="outline" @click="emit('update:open', false)">取消</UiButton>
          <UiButton variant="primary" :disabled="!aiEnabled || !hasAnyLinkOption || !targetLinks.length" @click="startLinkOrganize">
            <Wand2 class="size-4" aria-hidden="true" />开始分析（{{ targetLinks.length }} 条）
          </UiButton>
        </template>
        <template v-else-if="linkStage === 'running'">
          <UiButton variant="outline" :disabled="stopRequested" @click="stopRequested = true">停止并预览</UiButton>
        </template>
        <template v-else>
          <label class="mr-auto inline-flex cursor-pointer items-center gap-1.5 text-xs text-[var(--ui-text-muted)]">
            <UiCheckbox v-model="autoSnapshot" :disabled="applyingLinks" />
            <span>应用前自动保存快照（可一键回滚）</span>
          </label>
          <UiButton variant="outline" :disabled="applyingLinks" @click="linkStage = 'config'">重新配置</UiButton>
          <UiButton variant="primary" :loading="applyingLinks" :disabled="!checkedLinkIds.size" @click="confirmApplyLinks">
            <Check v-if="!applyingLinks" class="size-4" aria-hidden="true" />应用已勾选变更（{{ checkedLinkIds.size }}）
          </UiButton>
        </template>
      </template>

      <!-- Tab 3 footer -->
      <template v-else>
        <template v-if="tagStage === 'config'">
          <UiButton variant="outline" @click="emit('update:open', false)">取消</UiButton>
          <UiButton variant="primary" :disabled="!aiEnabled" @click="runTagPlan">
            <Tag class="size-4" aria-hidden="true" />扫描全站同义标签
          </UiButton>
        </template>
        <template v-else-if="tagStage === 'review'">
          <UiButton variant="outline" :disabled="tagApplying" @click="tagStage = 'config'">重新扫描</UiButton>
          <UiButton variant="primary" :loading="tagApplying" :disabled="!tagCheckedKeys.size" @click="confirmApplyTags">
            <Check v-if="!tagApplying" class="size-4" aria-hidden="true" />一键合并已勾选（{{ tagCheckedKeys.size }} 组）
          </UiButton>
        </template>
      </template>
    </template>
  </UiDialog>
</template>
