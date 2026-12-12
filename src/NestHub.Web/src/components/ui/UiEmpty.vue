<script setup lang="ts">
import { Inbox } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

defineProps<{
  title?: string
  description?: string
  class?: string
}>()
</script>

<template>
  <div :class="cn('flex flex-col items-center justify-center py-12 px-6 text-center', $props.class)">
    <div class="mb-3 flex size-11 items-center justify-center rounded-xl bg-[var(--ui-subtle)] text-[var(--ui-text-subtle)]">
      <slot name="icon">
        <Inbox class="size-5" />
      </slot>
    </div>
    <h4 v-if="title" class="m-0 text-sm font-semibold text-[var(--ui-text)]">{{ title }}</h4>
    <p v-if="description" class="m-0 mt-1 max-w-sm text-[13px] leading-relaxed text-[var(--ui-text-muted)]">
      {{ description }}
    </p>
    <div v-if="$slots.action" class="mt-4">
      <slot name="action" />
    </div>
  </div>
</template>
