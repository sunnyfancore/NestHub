<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Check, ExternalLink, RefreshCw, Trash2, X } from 'lucide-vue-next'
import {
  approveSubmission,
  deleteSubmission,
  getAdminCategories,
  getSubmissions,
  rejectSubmission,
} from '@/api/admin'
import { UiAlert, UiBadge, UiButton, UiDialog, UiEmpty, UiInput, UiSelect, UiSpinner, UiTextarea } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { notifyPortalDataChanged } from '@/lib/portalEvents'
import type { AdminCategoryItem, LinkSubmissionItem } from '@/types/models'

type FilterStatus = 'pending' | 'approved' | 'rejected' | 'all'

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)
let loadSeq = 0
let viewGen = 0

const statusFilter = ref<FilterStatus>('pending')
const loading = ref(false)
const loadError = ref('')
const items = ref<LinkSubmissionItem[]>([])
const categories = ref<AdminCategoryItem[]>([])
const busyId = ref('')

const approveOpen = ref(false)
const approving = ref(false)
const activeItem = ref<LinkSubmissionItem | null>(null)
const approveForm = ref({ categoryId: '', title: '', url: '', description: '', tags: '' })

const categoryOptions = computed(() =>
  categories.value.map(c => ({
    value: c.id,
    label: c.parentName ? `${c.parentName} / ${c.name}` : c.name,
  })),
)

function formatDate(value?: string | null) {
  if (!value) return '—'
  const date = new Date(/[zZ]|[+-]\d\d:\d\d$/.test(value) ? value : `${value}Z`)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

function statusLabel(status: LinkSubmissionItem['status']) {
  if (status === 'approved') return { text: '已通过', variant: 'success' as const }
  if (status === 'rejected') return { text: '已拒绝', variant: 'danger' as const }
  return { text: '待审核', variant: 'warning' as const }
}

async function load() {
  const seq = ++loadSeq
  const tenant = targetTenantId.value
  loading.value = true
  loadError.value = ''
  try {
    const [list, cats] = await Promise.all([getSubmissions(statusFilter.value, tenant), getAdminCategories(tenant)])
    if (seq !== loadSeq || tenant !== targetTenantId.value) return
    items.value = list
    categories.value = cats
  } catch (err: any) {
    if (seq === loadSeq && tenant === targetTenantId.value) {
      loadError.value = err?.response?.data?.message || err?.message || '加载投稿列表失败。'
    }
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function openApprove(item: LinkSubmissionItem) {
  activeItem.value = item
  const matched = categories.value.find(c => item.suggestedCategory && c.name.includes(item.suggestedCategory))
  approveForm.value = {
    categoryId: matched?.id || categories.value[0]?.id || '',
    title: item.title,
    url: item.url,
    description: item.description || '',
    tags: '',
  }
  approveOpen.value = true
}

async function submitApprove() {
  if (!activeItem.value || approving.value || busyId.value) return
  if (!approveForm.value.categoryId) {
    toast.warning('请先选择归属分类')
    return
  }
  const gen = viewGen
  const tenant = targetTenantId.value
  approving.value = true
  try {
    await approveSubmission(activeItem.value.id, {
      categoryId: approveForm.value.categoryId,
      title: approveForm.value.title.trim(),
      url: approveForm.value.url.trim(),
      description: approveForm.value.description.trim() || undefined,
      tags: approveForm.value.tags.trim() || undefined,
    }, tenant)
    if (gen !== viewGen || tenant !== targetTenantId.value) return
    toast.success('已审核通过并收录到导航空间。')
    approveOpen.value = false
    notifyPortalDataChanged()
    await load()
  } catch (err: any) {
    if (gen === viewGen && tenant === targetTenantId.value) toast.error(err?.response?.data?.message || '审核通过失败')
  } finally {
    if (gen === viewGen && tenant === targetTenantId.value) approving.value = false
  }
}

async function handleReject(item: LinkSubmissionItem) {
  if (busyId.value || approving.value) return
  const gen = viewGen
  const tenant = targetTenantId.value
  busyId.value = item.id
  try {
    await rejectSubmission(item.id, tenant)
    if (gen !== viewGen || tenant !== targetTenantId.value) return
    toast.success('已标记为拒绝')
    await load()
  } catch (err: any) {
    if (gen === viewGen && tenant === targetTenantId.value) toast.error(err?.response?.data?.message || '操作失败')
  } finally {
    if (gen === viewGen && tenant === targetTenantId.value) busyId.value = ''
  }
}

async function handleDelete(item: LinkSubmissionItem) {
  if (busyId.value || approving.value) return
  const gen = viewGen
  const tenant = targetTenantId.value
  const ok = await confirmDialog({
    title: '删除投稿记录',
    message: `确定删除投稿「${item.title}」？`,
    confirmText: '删除',
    variant: 'danger',
  })
  if (!ok || busyId.value || approving.value || gen !== viewGen || tenant !== targetTenantId.value) return
  busyId.value = item.id
  try {
    await deleteSubmission(item.id, tenant)
    if (gen !== viewGen || tenant !== targetTenantId.value) return
    toast.success('已删除投稿记录')
    await load()
  } catch (err: any) {
    if (gen === viewGen && tenant === targetTenantId.value) toast.error(err?.response?.data?.message || '删除失败')
  } finally {
    if (gen === viewGen && tenant === targetTenantId.value) busyId.value = ''
  }
}

function setFilter(next: FilterStatus) {
  if (statusFilter.value === next) return
  statusFilter.value = next
  void load()
}

watch(() => route.path, () => {
  ++loadSeq
  ++viewGen
  loading.value = false
  approving.value = false
  busyId.value = ''
  approveOpen.value = false
  activeItem.value = null
  items.value = []
  categories.value = []
  loadError.value = ''
  void load()
})

onMounted(() => { void load() })
onBeforeUnmount(() => { ++loadSeq; ++viewGen })
</script>

<template>
  <div class="mx-auto grid w-full min-w-0 max-w-5xl gap-5 text-[var(--ui-text)]">
    <header class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">{{ targetTenantId ? '公共投稿审核' : '访客投稿审核' }}</h1>
          <UiBadge v-if="targetTenantId" variant="accent">公共空间</UiBadge>
        </div>
        <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">
          可在「站点设置」中开启或关闭首页「推荐好站」入口，审核通过后一键收录为书签。
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <div class="inline-flex rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-0.5 text-xs">
          <button
            v-for="tab in ([
              { id: 'pending', label: '待审核' },
              { id: 'approved', label: '已通过' },
              { id: 'rejected', label: '已拒绝' },
              { id: 'all', label: '全部' },
            ] as const)"
            :key="tab.id"
            type="button"
            class="cursor-pointer rounded-[9px] px-3 py-1.5 transition-all"
            :class="statusFilter === tab.id ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs' : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]'"
            @click="setFilter(tab.id)"
          >
            {{ tab.label }}
          </button>
        </div>
        <UiButton variant="outline" class="h-10 sm:h-9" :loading="loading" @click="load">
          <RefreshCw v-if="!loading" class="size-4" aria-hidden="true" />
          刷新
        </UiButton>
      </div>
    </header>

    <UiAlert v-if="loadError" variant="danger" :description="loadError" />

    <div v-if="loading && !items.length" class="flex min-h-48 items-center justify-center rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)]">
      <UiSpinner label="正在加载投稿记录…" />
    </div>

    <div v-else-if="!items.length" class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] py-6">
      <UiEmpty title="暂无投稿记录" description="开启站点设置中的「访客推荐好站」后，访客推荐的网址会显示在这里。" />
    </div>

    <div v-else class="grid gap-3">
      <article
        v-for="item in items"
        :key="item.id"
        class="flex flex-wrap items-start justify-between gap-4 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 shadow-2xs sm:p-5"
      >
        <div class="min-w-0 flex-1 space-y-1.5">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-sm font-semibold text-[var(--ui-text)]">{{ item.title }}</h2>
            <UiBadge :variant="statusLabel(item.status).variant">{{ statusLabel(item.status).text }}</UiBadge>
            <UiBadge v-if="item.suggestedCategory" variant="default">建议分类：{{ item.suggestedCategory }}</UiBadge>
          </div>
          <a
            :href="item.url"
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1 break-all text-xs text-[var(--ui-accent-ink)] hover:underline"
          >
            {{ item.url }}
            <ExternalLink class="size-3 shrink-0" aria-hidden="true" />
          </a>
          <p v-if="item.description" class="text-xs text-[var(--ui-text-muted)]">{{ item.description }}</p>
          <p class="text-[11px] text-[var(--ui-text-subtle)]">
            投稿人：{{ item.submitterName || '匿名访客' }} · 提交于 {{ formatDate(item.createdAt) }}
          </p>
        </div>

        <div class="flex items-center gap-2">
          <template v-if="item.status === 'pending'">
            <UiButton variant="primary" size="sm" :disabled="busyId === item.id" @click="openApprove(item)">
              <Check class="size-3.5" aria-hidden="true" />
              通过收录
            </UiButton>
            <UiButton variant="outline" size="sm" :loading="busyId === item.id" @click="handleReject(item)">
              <X class="size-3.5" aria-hidden="true" />
              拒绝
            </UiButton>
          </template>
          <UiButton
            variant="ghost"
            size="icon"
            class="text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)]"
            aria-label="删除投稿记录"
            :disabled="busyId === item.id"
            @click="handleDelete(item)"
          >
            <Trash2 class="size-4" aria-hidden="true" />
          </UiButton>
        </div>
      </article>
    </div>

    <UiDialog
      :open="approveOpen"
      title="审核通过并收录"
      max-width="500px"
      :prevent-close="approving"
      @update:open="approveOpen = $event"
    >
      <form class="space-y-3.5" @submit.prevent="submitApprove">
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">归属分类</label>
          <UiSelect v-model="approveForm.categoryId" :options="categoryOptions" placeholder="选择分类" />
        </div>
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">标题</label>
          <UiInput v-model="approveForm.title" :maxlength="120" />
        </div>
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">网址</label>
          <UiInput v-model="approveForm.url" type="url" :maxlength="1024" />
        </div>
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">简介</label>
          <UiTextarea v-model="approveForm.description" :rows="2" :maxlength="500" />
        </div>
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">标签</label>
          <UiInput v-model="approveForm.tags" :maxlength="255" placeholder="多个标签用逗号分隔" />
        </div>
      </form>
      <template #footer>
        <UiButton variant="outline" :disabled="approving" @click="approveOpen = false">取消</UiButton>
        <UiButton variant="primary" :loading="approving" @click="submitApprove">确认收录</UiButton>
      </template>
    </UiDialog>
  </div>
</template>
