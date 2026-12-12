<script setup lang="ts">
import { computed } from 'vue'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'
import UiSelect from './UiSelect.vue'

const props = withDefaults(
  defineProps<{
    page: number
    pageSize: number
    total: number
    pageSizes?: number[]
  }>(),
  {
    pageSizes: () => [10, 20, 50, 100],
  },
)

const emit = defineEmits<{
  'update:page': [value: number]
  'update:pageSize': [value: number]
}>()

const totalPages = computed(() => Math.max(1, Math.ceil(props.total / props.pageSize)))

const sizeOptions = computed(() =>
  props.pageSizes.map((n) => ({ label: `${n} 条/页`, value: n })),
)

const visiblePages = computed<Array<number | 'ellipsis'>>(() => {
  const max = totalPages.value
  const current = props.page
  if (max <= 7) return Array.from({ length: max }, (_, i) => i + 1)
  const pages: Array<number | 'ellipsis'> = [1]
  const start = Math.max(2, current - 1)
  const end = Math.min(max - 1, current + 1)
  if (start > 2) pages.push('ellipsis')
  for (let p = start; p <= end; p++) pages.push(p)
  if (end < max - 1) pages.push('ellipsis')
  pages.push(max)
  return pages
})

function setPage(next: number) {
  const clamped = Math.max(1, Math.min(totalPages.value, next))
  if (clamped !== props.page) emit('update:page', clamped)
}

function setSize(next: string) {
  const parsed = Number(next)
  if (Number.isFinite(parsed) && parsed > 0) {
    emit('update:pageSize', parsed)
    emit('update:page', 1)
  }
}
</script>

<template>
  <div class="flex flex-wrap items-center justify-between gap-3 text-[13px] text-[var(--ui-text-muted)]">
    <div class="flex items-center gap-3">
      <span class="tabular-nums">共 <strong class="font-semibold text-[var(--ui-text)]">{{ total }}</strong> 条</span>
      <div class="w-28">
        <UiSelect
          :model-value="pageSize"
          :options="sizeOptions"
          size="sm"
          aria-label="每页条数"
          @update:model-value="setSize"
        />
      </div>
    </div>

    <div class="flex items-center gap-1">
      <button
        type="button"
        :disabled="page <= 1"
        aria-label="上一页"
        class="inline-flex size-8 items-center justify-center rounded-lg border border-[var(--ui-border)] bg-[var(--ui-bg)] text-[var(--ui-text-muted)] transition-colors hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] disabled:opacity-40 disabled:pointer-events-none cursor-pointer"
        @click="setPage(page - 1)"
      >
        <ChevronLeft class="size-4" />
      </button>

      <template v-for="(item, idx) in visiblePages" :key="`${item}-${idx}`">
        <span v-if="item === 'ellipsis'" class="px-1.5 text-[var(--ui-text-subtle)] select-none">…</span>
        <button
          v-else
          type="button"
          class="inline-flex h-8 min-w-8 items-center justify-center rounded-lg border px-2 text-[13px] font-medium tabular-nums transition-colors cursor-pointer"
          :class="
            item === page
              ? 'border-[var(--ui-accent)] bg-[var(--ui-accent)] text-[var(--ui-accent-fg)]'
              : 'border-transparent bg-transparent text-[var(--ui-text-muted)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)]'
          "
          :aria-current="item === page ? 'page' : undefined"
          @click="setPage(item)"
        >
          {{ item }}
        </button>
      </template>

      <button
        type="button"
        :disabled="page >= totalPages"
        aria-label="下一页"
        class="inline-flex size-8 items-center justify-center rounded-lg border border-[var(--ui-border)] bg-[var(--ui-bg)] text-[var(--ui-text-muted)] transition-colors hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] disabled:opacity-40 disabled:pointer-events-none cursor-pointer"
        @click="setPage(page + 1)"
      >
        <ChevronRight class="size-4" />
      </button>
    </div>
  </div>
</template>
