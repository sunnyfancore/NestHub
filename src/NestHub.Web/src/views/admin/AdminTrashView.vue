<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { FolderTree, Link2, RefreshCw, RotateCcw, Trash2 } from 'lucide-vue-next'
import { getTrash, purgeTrash, restoreTrash } from '@/api/admin'
import { UiAlert, UiBadge, UiButton, UiEmpty, UiSpinner } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { notifyPortalDataChanged } from '@/lib/portalEvents'
import type { TrashResponse } from '@/types/models'

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)

const loading = ref(false)
const busy = ref(false)
const loadError = ref('')
const data = ref<TrashResponse>({ retentionDays: 30, categories: [], links: [] })
let loadSeq = 0
let viewGen = 0

const totalCount = computed(() => data.value.categories.length + data.value.links.length)

function formatDate(value?: string | null) {
  if (!value) return '—'
  const date = new Date(/[zZ]|[+-]\d\d:\d\d$/.test(value) ? value : `${value}Z`)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

async function load() {
  const seq = ++loadSeq
  const tenant = targetTenantId.value
  loading.value = true
  loadError.value = ''
  try {
    const res = await getTrash(tenant)
    if (seq !== loadSeq || tenant !== targetTenantId.value) return
    data.value = res
  } catch (err: any) {
    if (seq === loadSeq && tenant === targetTenantId.value) {
      loadError.value = err?.response?.data?.message || err?.message || '加载回收站失败。'
    }
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function handleRestoreCategory(id: string) {
  if (busy.value) return
  const gen = viewGen
  const tenant = targetTenantId.value
  busy.value = true
  try {
    const res = await restoreTrash({ categoryIds: [id] }, tenant)
    if (gen !== viewGen || tenant !== targetTenantId.value) return
    toast.success(`已还原 ${res.categoriesRestored} 个分类及 ${res.linksRestored} 条链接。`)
    notifyPortalDataChanged()
    await load()
  } catch (err: any) {
    if (gen === viewGen && tenant === targetTenantId.value) toast.error(err?.response?.data?.message || '还原失败')
  } finally {
    if (gen === viewGen && tenant === targetTenantId.value) busy.value = false
  }
}

async function handleRestoreLink(id: string) {
  if (busy.value) return
  const gen = viewGen
  const tenant = targetTenantId.value
  busy.value = true
  try {
    const res = await restoreTrash({ linkIds: [id] }, tenant)
    if (gen !== viewGen || tenant !== targetTenantId.value) return
    toast.success(`已还原 ${res.linksRestored} 条书签${res.categoriesRestored ? `（同步恢复 ${res.categoriesRestored} 个所属分类）` : ''}。`)
    notifyPortalDataChanged()
    await load()
  } catch (err: any) {
    if (gen === viewGen && tenant === targetTenantId.value) toast.error(err?.response?.data?.message || '还原失败')
  } finally {
    if (gen === viewGen && tenant === targetTenantId.value) busy.value = false
  }
}

async function handlePurge(payload: { categoryIds?: string[]; linkIds?: string[]; purgeAll?: boolean }, message: string) {
  if (busy.value) return
  const gen = viewGen
  const tenant = targetTenantId.value
  const confirmed = await confirmDialog({
    title: '彻底删除确认',
    message,
    confirmText: '彻底删除',
    variant: 'danger',
  })
  if (!confirmed || busy.value || gen !== viewGen || tenant !== targetTenantId.value) return
  busy.value = true
  try {
    const res = await purgeTrash(payload, tenant)
    if (gen !== viewGen || tenant !== targetTenantId.value) return
    toast.success(`已彻底清理 ${res.categoriesPurged} 个分类、${res.linksPurged} 条书签。`)
    await load()
  } catch (err: any) {
    if (gen === viewGen && tenant === targetTenantId.value) toast.error(err?.response?.data?.message || '彻底删除失败')
  } finally {
    if (gen === viewGen && tenant === targetTenantId.value) busy.value = false
  }
}

watch(() => route.path, () => {
  ++loadSeq
  ++viewGen
  loading.value = false
  busy.value = false
  data.value = { retentionDays: 30, categories: [], links: [] }
  loadError.value = ''
  void load()
})

onMounted(() => { void load() })
onBeforeUnmount(() => { ++loadSeq; ++viewGen })
</script>

<template>
  <div class="admin-page space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="m-0 text-lg font-semibold text-[var(--ui-text)]">{{ targetTenantId ? '公共回收站' : '回收站' }}</h2>
        <p class="mt-1 mb-0 text-xs text-[var(--ui-text-muted)]">
          已删除的分类与书签将保留 {{ data.retentionDays }} 天，到期后由后台自动永久清理。
        </p>
      </div>
      <div class="flex items-center gap-2">
        <UiButton variant="outline" size="sm" :loading="loading" @click="load">
          <RefreshCw class="size-3.5" aria-hidden="true" />
          刷新
        </UiButton>
        <UiButton
          v-if="totalCount > 0"
          variant="danger"
          size="sm"
          :disabled="busy"
          @click="handlePurge({ purgeAll: true }, '确定永久清空回收站中的全部记录？此操作不可撤销。')"
        >
          <Trash2 class="size-3.5" aria-hidden="true" />
          清空回收站
        </UiButton>
      </div>
    </div>

    <UiAlert v-if="loadError" variant="danger">{{ loadError }}</UiAlert>

    <div v-if="loading && totalCount === 0" class="flex justify-center py-12">
      <UiSpinner />
    </div>

    <UiEmpty v-else-if="totalCount === 0" title="回收站为空" description="删除分类或书签后会暂存在这里，支持随时一键还原。" />

    <template v-else>
      <section v-if="data.categories.length" class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 space-y-3">
        <div class="flex items-center gap-2">
          <FolderTree class="size-4 text-[var(--ui-accent-ink)]" aria-hidden="true" />
          <h3 class="m-0 text-sm font-semibold text-[var(--ui-text)]">已删除分类</h3>
          <UiBadge variant="default">{{ data.categories.length }}</UiBadge>
        </div>
        <div class="divide-y divide-[var(--ui-border)]">
          <div
            v-for="cat in data.categories"
            :key="cat.id"
            class="flex flex-wrap items-center justify-between gap-3 py-2.5"
          >
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="font-medium text-sm text-[var(--ui-text)]">{{ cat.name }}</span>
                <UiBadge v-if="cat.linkCount" variant="accent">含 {{ cat.linkCount }} 条书签</UiBadge>
              </div>
              <p class="mt-0.5 mb-0 text-xs text-[var(--ui-text-muted)]">
                删除于 {{ formatDate(cat.deletedAt) }} · 到期清理 {{ formatDate(cat.expiresAt) }}
              </p>
            </div>
            <div class="flex items-center gap-2">
              <UiButton variant="outline" size="sm" :disabled="busy" @click="handleRestoreCategory(cat.id)">
                <RotateCcw class="size-3.5" aria-hidden="true" />
                还原
              </UiButton>
              <UiButton
                variant="ghost"
                size="sm"
                :disabled="busy"
                @click="handlePurge({ categoryIds: [cat.id] }, `彻底删除分类「${cat.name}」？此操作不可撤销。`)"
              >
                <Trash2 class="size-3.5 text-[var(--ui-danger)]" aria-hidden="true" />
              </UiButton>
            </div>
          </div>
        </div>
      </section>

      <section v-if="data.links.length" class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 space-y-3">
        <div class="flex items-center gap-2">
          <Link2 class="size-4 text-[var(--ui-accent-ink)]" aria-hidden="true" />
          <h3 class="m-0 text-sm font-semibold text-[var(--ui-text)]">已删除书签</h3>
          <UiBadge variant="default">{{ data.links.length }}</UiBadge>
        </div>
        <div class="divide-y divide-[var(--ui-border)]">
          <div
            v-for="link in data.links"
            :key="link.id"
            class="flex flex-wrap items-center justify-between gap-3 py-2.5"
          >
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="font-medium text-sm text-[var(--ui-text)] truncate">{{ link.title }}</span>
                <UiBadge v-if="link.categoryName" variant="default">{{ link.categoryName }}</UiBadge>
              </div>
              <p class="mt-0.5 mb-0 text-xs text-[var(--ui-text-subtle)] truncate">{{ link.url }}</p>
              <p class="mt-0.5 mb-0 text-[11px] text-[var(--ui-text-muted)]">
                删除于 {{ formatDate(link.deletedAt) }} · 到期清理 {{ formatDate(link.expiresAt) }}
              </p>
            </div>
            <div class="flex items-center gap-2">
              <UiButton variant="outline" size="sm" :disabled="busy" @click="handleRestoreLink(link.id)">
                <RotateCcw class="size-3.5" aria-hidden="true" />
                还原
              </UiButton>
              <UiButton
                variant="ghost"
                size="sm"
                :disabled="busy"
                @click="handlePurge({ linkIds: [link.id] }, `彻底删除书签「${link.title}」？此操作不可撤销。`)"
              >
                <Trash2 class="size-3.5 text-[var(--ui-danger)]" aria-hidden="true" />
              </UiButton>
            </div>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>
