<script setup lang="ts">
import { Loader2 } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

withDefaults(
  defineProps<{
    overlay?: boolean
    label?: string
    class?: string
  }>(),
  {
    overlay: false,
  },
)
</script>

<template>
  <div
    v-if="overlay"
    :class="
      cn(
        'absolute inset-0 z-20 flex flex-col items-center justify-center gap-2 rounded-[inherit] bg-[color-mix(in_srgb,var(--ui-bg)_75%,transparent)] backdrop-blur-[1px]',
        $props.class,
      )
    "
    role="status"
    aria-live="polite"
  >
    <Loader2 class="size-5 animate-spin text-[var(--ui-accent)]" />
    <span v-if="label" class="text-xs text-[var(--ui-text-muted)]">{{ label }}</span>
  </div>
  <span v-else :class="cn('inline-flex items-center gap-2 text-xs text-[var(--ui-text-muted)]', $props.class)">
    <Loader2 class="size-4 animate-spin text-[var(--ui-accent)]" />
    <span v-if="label">{{ label }}</span>
  </span>
</template>
