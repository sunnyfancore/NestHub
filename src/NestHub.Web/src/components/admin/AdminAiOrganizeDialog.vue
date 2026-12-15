<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowRight, Check, FolderPlus, ShieldCheck, Square, Wand2 } from 'lucide-vue-next'
import { applyAiOrganize, getAiConfig, previewAiOrganize } from '@/api/admin'
import { UiAlert, UiBadge, UiButton, UiCheckbox, UiDialog, UiEmpty, UiSpinner } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import type {
  AdminCategoryItem,
  AdminLinkItem,
  AiOrganizeChangeInput,
  AiOrganizeOptions,
  AiOrganizeSuggestion,
} from '@/types/models'

type ScopeMode = 'missing' | 'all' | 'selected'
type Stage = 'config' | 'running' | 'review'

const props = defineProps<{
  open: boolean
  links: AdminLinkItem[]
  categories: AdminCategoryItem[]
  selectedIds: string[]
  initialScope?: ScopeMode
  targetTenantId?: string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  applied: []
}>()

const router = useRouter()

const stage = ref<Stage>('config')
const scope = ref<ScopeMode>('missing')
const options = ref<AiOrganizeOptions>({
  cleanTitle: true,
  fillDescription: true,
  fillTags: true,
  recategorize: true,
  allowNewCategories: true,
  onlyMissingMeta: true,
})

const aiChecked = ref(false)
const aiEnabled = ref(false)
const aiModel = ref('')
const aiLoadError = ref('')

const analyzing = ref(false)
const stopRequested = ref(false)
const applying = ref(false)
const processedCount = ref(0)
const totalCount = ref(0)
const currentBatch = ref(0)
const totalBatches = ref(0)
const batchErrors = ref<string[]>([])
const skippedPrivateServer = ref(0)
const suggestions = ref<AiOrganizeSuggestion[]>([])
const checkedIds = ref(new Set<string>())
const showChangedOnly = ref(true)

let runSeq = 0

/** 计算所有属于私密分类（或私密父分类后代）的分类 ID，前端先过滤，后端再次强制过滤。 */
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

const visibleLinks = computed(() =>
  props.links.filter(link => link.categoryId && !privateCategoryIds.value.has(link.categoryId)),
)
const localPrivateCount = computed(() => props.links.length - visibleLinks.value.length)

const missingMetaLinks = computed(() =>
  visibleLinks.value.filter(link => !link.description?.trim() || !link.tags?.trim()),
)
const selectedVisibleLinks = computed(() => {
  const sel = new Set(props.selectedIds)
  return visibleLinks.value.filter(link => sel.has(link.id))
})

const targetLinks = computed(() => {
  if (scope.value === 'selected') return selectedVisibleLinks.value
  if (scope.value === 'missing') return missingMetaLinks.value
  return visibleLinks.value
})

const changedItems = computed(() => suggestions.value.filter(item => item.changed))
const displayedItems = computed(() => (showChangedOnly.value ? changedItems.value : suggestions.value))
const newCategoryNames = computed(() => {
  const names = new Set<string>()
  for (const item of suggestions.value) {
    if (checkedIds.value.has(item.id) && item.isNewCategory && item.categoryName) {
      names.add(item.categoryName)
    }
  }
  return [...names]
})

const progressPercent = computed(() => {
  if (!totalCount.value) return 0
  return Math.min(100, Math.round((processedCount.value / totalCount.value) * 100))
})

const hasAnyActionOption = computed(
  () => options.value.cleanTitle || options.value.fillDescription || options.value.fillTags || options.value.recategorize,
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
    aiModel.value = cfg.model || ''
  } catch (error: any) {
    if (seq !== runSeq || !props.open) return
    aiEnabled.value = false
    aiLoadError.value = error?.response?.data?.message || '读取 AI 配置失败。'
  } finally {
    if (seq === runSeq) aiChecked.value = true
  }
}

function resetState() {
  ++runSeq
  stage.value = 'config'
  analyzing.value = false
  stopRequested.value = false
  applying.value = false
  processedCount.value = 0
  totalCount.value = 0
  currentBatch.value = 0
  totalBatches.value = 0
  batchErrors.value = []
  skippedPrivateServer.value = 0
  suggestions.value = []
  checkedIds.value = new Set()
  showChangedOnly.value = true
  if (props.initialScope === 'selected' && selectedVisibleLinks.value.length > 0) {
    scope.value = 'selected'
  } else if (missingMetaLinks.value.length > 0) {
    scope.value = 'missing'
  } else {
    scope.value = 'all'
  }
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      resetState()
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
  void router.push(props.targetTenantId ? '/admin/public-site' : '/admin/site')
}

async function startOrganize() {
  if (analyzing.value || applying.value) return
  if (!aiEnabled.value) {
    toast.warning('请先在「站点设置」启用并配置 AI 接口。')
    return
  }
  if (!hasAnyActionOption.value) {
    toast.warning('请至少勾选一项整理内容。')
    return
  }
  const list = targetLinks.value
  if (!list.length) {
    toast.warning('当前范围内没有需要整理的非私密书签。')
    return
  }

  const BATCH_SIZE = 15
  const seq = ++runSeq
  const tenant = props.targetTenantId
  stage.value = 'running'
  analyzing.value = true
  stopRequested.value = false
  processedCount.value = 0
  totalCount.value = list.length
  currentBatch.value = 0
  totalBatches.value = Math.ceil(list.length / BATCH_SIZE)
  batchErrors.value = []
  skippedPrivateServer.value = 0
  suggestions.value = []
  checkedIds.value = new Set()

  const nextChecked = new Set<string>()
  const collected: AiOrganizeSuggestion[] = []

  try {
    for (let i = 0; i < list.length; i += BATCH_SIZE) {
      if (stopRequested.value || seq !== runSeq || !props.open || tenant !== props.targetTenantId) break
      currentBatch.value = Math.floor(i / BATCH_SIZE) + 1
      const chunk = list.slice(i, i + BATCH_SIZE)
      try {
        const res = await previewAiOrganize(
          { linkIds: chunk.map(item => item.id), options: { ...options.value } },
          tenant,
        )
        if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
        skippedPrivateServer.value += res.skippedPrivate || 0
        for (const item of res.items || []) {
          collected.push(item)
          if (item.changed) nextChecked.add(item.id)
        }
        suggestions.value = [...collected]
        checkedIds.value = new Set(nextChecked)
      } catch (error: any) {
        if (seq !== runSeq || !props.open || tenant !== props.targetTenantId) return
        const msg = error?.response?.data?.message || error?.message || '模型请求超时或返回异常'
        batchErrors.value.push(`第 ${currentBatch.value} 批（${chunk.length} 条）失败：${msg}`)
      } finally {
        if (seq === runSeq) {
          processedCount.value = Math.min(list.length, i + chunk.length)
        }
      }
    }
    if (seq === runSeq && props.open) {
      stage.value = 'review'
    }
  } finally {
    if (seq === runSeq) analyzing.value = false
  }
}

function stopAnalyze() {
  stopRequested.value = true
}

function toggleItem(id: string, checked: boolean) {
  const next = new Set(checkedIds.value)
  if (checked) next.add(id)
  else next.delete(id)
  checkedIds.value = next
}

function selectAllChanged() {
  checkedIds.value = new Set(changedItems.value.map(item => item.id))
}

function clearChecked() {
  checkedIds.value = new Set()
}

async function confirmApply() {
  if (applying.value || analyzing.value) return
  const chosen = suggestions.value.filter(item => checkedIds.value.has(item.id) && item.changed)
  if (!chosen.length) {
    toast.warning('请先勾选至少一条要应用的变更。')
    return
  }

  const seq = ++runSeq
  const tenant = props.targetTenantId
  applying.value = true
  try {
    let totalUpdated = 0
    let totalCreatedCats = 0
    let totalSkipped = 0
    const changes: AiOrganizeChangeInput[] = chosen.map(item => ({
      id: item.id,
      title: item.title,
      description: item.description,
      tags: item.tags,
      categoryId: item.isNewCategory ? undefined : item.categoryId || undefined,
      newCategoryName: item.isNewCategory ? item.categoryName : undefined,
    }))
    for (let i = 0; i < changes.length; i += 200) {
      const res = await applyAiOrganize(changes.slice(i, i + 200), tenant)
      if (seq !== runSeq || tenant !== props.targetTenantId) return
      totalUpdated += res.updated || 0
      totalCreatedCats += res.categoriesCreated || 0
      totalSkipped += res.skipped || 0
    }
    const parts = [`已更新 ${totalUpdated} 条书签`]
    if (totalCreatedCats > 0) parts.push(`新建 ${totalCreatedCats} 个分类`)
    if (totalSkipped > 0) parts.push(`跳过 ${totalSkipped} 条`)
    toast.success(`AI 整理完成：${parts.join('，')}。`)
    emit('applied')
    emit('update:open', false)
  } catch (error: any) {
    if (seq === runSeq) {
      toast.error(error?.response?.data?.message || '应用 AI 整理结果失败。')
    }
  } finally {
    if (seq === runSeq) applying.value = false
  }
}
</script>

<template>
  <UiDialog
    :open="open"
    title="AI 整站智能整理"
    description="分批分析非私密书签并生成对比预览，确认勾选后才一次性写入数据库。"
    max-width="820px"
    :prevent-close="analyzing || applying"
    @update:open="emit('update:open', $event)"
  >
    <div class="space-y-4">
      <UiAlert v-if="aiLoadError" variant="warning" :title="aiLoadError" />
      <UiAlert
        v-else-if="aiChecked && !aiEnabled"
        variant="warning"
        title="尚未启用 AI 智能整理服务"
        description="请先在「站点设置 → AI 智能整理」填入兼容 OpenAI 的接口地址、密钥和模型并开启开关。"
      >
        <template #action>
          <UiButton size="sm" variant="primary" @click="goToAiSettings">前往配置</UiButton>
        </template>
      </UiAlert>

      <!-- Stage 1: 配置整理范围与策略 -->
      <template v-if="stage === 'config'">
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3.5 py-2.5 text-xs text-[var(--ui-text-muted)]">
          <span class="inline-flex items-center gap-1.5">
            <ShieldCheck class="size-4 text-[var(--ui-success)]" aria-hidden="true" />
            <span>隐私保护：已自动排除 <strong class="text-[var(--ui-text)]">{{ localPrivateCount }}</strong> 条私密分类书签，绝不发送至外部模型。</span>
          </span>
          <UiBadge v-if="aiEnabled && aiModel" variant="accent">模型：{{ aiModel }}</UiBadge>
        </div>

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
              <span class="text-xs text-[var(--ui-text-muted)]">全面体检与重新归类整站书签</span>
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

        <fieldset class="space-y-2.5">
          <legend class="text-[13px] font-semibold text-[var(--ui-text)]">2. 选择 AI 整理项</legend>
          <div class="grid gap-2.5 rounded-xl border border-[var(--ui-border)] p-3.5 sm:grid-cols-2">
            <UiCheckbox v-model="options.cleanTitle" label="精简冗余标题（去掉「- 官方网站」等营销后缀）" />
            <UiCheckbox v-model="options.fillDescription" label="自动生成 / 优化中文简介" />
            <UiCheckbox v-model="options.fillTags" label="自动生成 1～3 个规范标签" />
            <UiCheckbox v-model="options.onlyMissingMeta" label="仅补齐空白简介/标签，保留我手写过的内容" />
            <UiCheckbox v-model="options.recategorize" label="智能重分归属分类（优先使用现有分类）" />
            <UiCheckbox
              v-model="options.allowNewCategories"
              :disabled="!options.recategorize"
              label="允许 AI 建议新建缺失分类（确认时自动创建）"
            />
          </div>
        </fieldset>
      </template>

      <!-- Stage 2: 实时分批分析进度 -->
      <template v-else-if="stage === 'running'">
        <div class="space-y-4 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-5">
          <div class="flex items-center justify-between gap-3">
            <div class="flex items-center gap-2.5">
              <UiSpinner />
              <div>
                <p class="m-0 text-sm font-semibold text-[var(--ui-text)]">
                  正在分批分析书签（第 {{ currentBatch }} / {{ totalBatches }} 批）…
                </p>
                <p class="mt-0.5 mb-0 text-xs text-[var(--ui-text-muted)]">
                  已完成 {{ processedCount }} / {{ totalCount }} 条 · 已发现 {{ changedItems.length }} 条可优化项
                </p>
              </div>
            </div>
            <span class="font-mono text-sm font-semibold tabular-nums text-[var(--ui-accent)]">{{ progressPercent }}%</span>
          </div>
          <div class="h-2 overflow-hidden rounded-full bg-[var(--ui-border)]">
            <div
              class="h-full rounded-full bg-[var(--ui-accent)] transition-[width] duration-300"
              :style="{ width: `${progressPercent}%` }"
            />
          </div>
          <p class="m-0 text-xs text-[var(--ui-text-subtle)]">
            每批 15 条安全并发，随时可点「停止并查看已分析结果」，不会丢失前面批次的建议。
          </p>
        </div>
      </template>

      <!-- Stage 3: 变更预览与勾选确认 -->
      <template v-else>
        <UiAlert
          v-if="batchErrors.length"
          variant="warning"
          :title="`有 ${batchErrors.length} 个批次分析失败，以下展示其余成功批次的建议`"
          :description="batchErrors.slice(0, 3).join('；')"
        />

        <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3.5 py-2.5 text-xs">
          <div class="flex flex-wrap items-center gap-2">
            <UiBadge>共分析 {{ suggestions.length }} 条</UiBadge>
            <UiBadge variant="accent">建议调整 {{ changedItems.length }} 条</UiBadge>
            <UiBadge v-if="newCategoryNames.length" variant="success">
              <FolderPlus class="mr-1 size-3" aria-hidden="true" />将新建 {{ newCategoryNames.length }} 个分类
            </UiBadge>
            <UiBadge variant="outline">已选 {{ checkedIds.size }} 条</UiBadge>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="text-xs font-medium text-[var(--ui-accent)] hover:underline"
              @click="showChangedOnly = !showChangedOnly"
            >
              {{ showChangedOnly ? `显示全部 (${suggestions.length})` : `仅看有变动 (${changedItems.length})` }}
            </button>
            <span class="text-[var(--ui-border-strong)]">|</span>
            <button type="button" class="text-xs font-medium text-[var(--ui-accent)] hover:underline" @click="selectAllChanged">全选有变动</button>
            <button type="button" class="text-xs text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]" @click="clearChecked">全不选</button>
          </div>
        </div>

        <div v-if="newCategoryNames.length" class="flex flex-wrap items-center gap-1.5 text-xs text-[var(--ui-text-muted)]">
          <span>待新建分类：</span>
          <UiBadge v-for="name in newCategoryNames" :key="name" variant="success">{{ name }}</UiBadge>
        </div>

        <UiEmpty
          v-if="!displayedItems.length"
          title="没有需要调整的书签"
          description="所选书签的标题、简介、标签和分类已经很整洁了。"
        />

        <ul v-else class="max-h-[48vh] divide-y divide-[var(--ui-border)] overflow-y-auto rounded-xl border border-[var(--ui-border)]">
          <li
            v-for="item in displayedItems"
            :key="item.id"
            class="flex items-start gap-3 px-3.5 py-3 text-sm transition-colors hover:bg-[var(--ui-hover)]"
            :class="{ 'bg-[var(--ui-accent-soft)]/35': checkedIds.has(item.id) }"
          >
            <UiCheckbox
              class="mt-0.5 shrink-0"
              :model-value="checkedIds.has(item.id)"
              :disabled="!item.changed || applying"
              @update:model-value="toggleItem(item.id, $event)"
            >
              <span class="sr-only">选择 {{ item.currentTitle }}</span>
            </UiCheckbox>

            <div class="min-w-0 flex-1 space-y-1.5">
              <div class="flex flex-wrap items-center gap-2">
                <template v-if="item.title !== item.currentTitle">
                  <span class="truncate text-xs text-[var(--ui-text-subtle)] line-through">{{ item.currentTitle }}</span>
                  <ArrowRight class="size-3 shrink-0 text-[var(--ui-accent)]" aria-hidden="true" />
                  <span class="truncate font-semibold text-[var(--ui-text)]">{{ item.title }}</span>
                </template>
                <span v-else class="truncate font-medium text-[var(--ui-text)]">{{ item.currentTitle }}</span>

                <UiBadge v-if="!item.changed" variant="outline">无需调整</UiBadge>
                <span v-else-if="item.reason" class="text-[11px] text-[var(--ui-text-subtle)]">· {{ item.reason }}</span>
              </div>

              <div class="flex flex-wrap items-center gap-1.5 text-xs">
                <template v-if="item.isNewCategory || item.categoryId !== item.currentCategoryId">
                  <UiBadge variant="outline">{{ item.currentCategoryName || '未分类' }}</UiBadge>
                  <ArrowRight class="size-3 text-[var(--ui-accent)]" aria-hidden="true" />
                  <UiBadge :variant="item.isNewCategory ? 'success' : 'accent'">
                    {{ item.categoryName }}{{ item.isNewCategory ? '（新建）' : '' }}
                  </UiBadge>
                </template>
                <UiBadge v-else variant="outline">{{ item.currentCategoryName || '未分类' }}</UiBadge>

                <template v-if="item.tags !== item.currentTags">
                  <span class="text-[var(--ui-text-subtle)]">标签：</span>
                  <span v-if="item.currentTags" class="text-[var(--ui-text-subtle)] line-through">{{ item.currentTags }}</span>
                  <ArrowRight v-if="item.currentTags" class="size-3 text-[var(--ui-accent)]" aria-hidden="true" />
                  <UiBadge variant="accent">{{ item.tags || '（清空）' }}</UiBadge>
                </template>
              </div>

              <div v-if="item.description !== item.currentDescription" class="text-xs leading-relaxed text-[var(--ui-text-muted)]">
                <span class="text-[var(--ui-text-subtle)]">简介：</span>
                <span v-if="item.currentDescription" class="mr-1.5 text-[var(--ui-text-subtle)] line-through">{{ item.currentDescription }}</span>
                <span class="text-[var(--ui-text)]">{{ item.description }}</span>
              </div>
            </div>
          </li>
        </ul>
      </template>
    </div>

    <template #footer>
      <template v-if="stage === 'config'">
        <UiButton @click="emit('update:open', false)">取消</UiButton>
        <UiButton
          variant="primary"
          :disabled="!aiChecked || !aiEnabled || !targetLinks.length || !hasAnyActionOption"
          @click="startOrganize"
        >
          <Wand2 class="size-4" aria-hidden="true" />开始智能分析（{{ targetLinks.length }} 条）
        </UiButton>
      </template>

      <template v-else-if="stage === 'running'">
        <UiButton variant="danger-outline" :disabled="stopRequested" @click="stopAnalyze">
          <Square class="size-3.5" aria-hidden="true" />{{ stopRequested ? '正在停止…' : '停止并预览已完成项' }}
        </UiButton>
      </template>

      <template v-else>
        <UiButton :disabled="applying" @click="stage = 'config'">重新配置</UiButton>
        <UiButton :disabled="applying" @click="emit('update:open', false)">关闭</UiButton>
        <UiButton
          variant="primary"
          :loading="applying"
          :disabled="!checkedIds.size || applying"
          @click="confirmApply"
        >
          <Check v-if="!applying" class="size-4" aria-hidden="true" />应用选中的 {{ checkedIds.size }} 项变更
        </UiButton>
      </template>
    </template>
  </UiDialog>
</template>
