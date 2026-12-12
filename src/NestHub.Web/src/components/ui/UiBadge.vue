<script setup lang="ts">
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    variant?: 'default' | 'accent' | 'success' | 'warning' | 'danger' | 'outline'
    dot?: boolean
    class?: string
  }>(),
  {
    variant: 'default',
    dot: false,
  },
)

const styles: Record<NonNullable<typeof props.variant>, string> = {
  default: 'bg-[var(--ui-subtle)] text-[var(--ui-text-muted)] border-transparent',
  accent: 'bg-[var(--ui-accent-soft)] text-[var(--ui-accent)] border-transparent',
  success: 'bg-[var(--ui-success-soft)] text-[var(--ui-success)] border-transparent',
  warning: 'bg-[var(--ui-warning-soft)] text-[var(--ui-warning)] border-transparent',
  danger: 'bg-[var(--ui-danger-soft)] text-[var(--ui-danger)] border-transparent',
  outline: 'bg-transparent text-[var(--ui-text-muted)] border-[var(--ui-border)]',
}
</script>

<template>
  <span
    :class="
      cn(
        'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium whitespace-nowrap',
        styles[variant],
        props.class,
      )
    "
  >
    <span v-if="dot" class="size-1.5 rounded-full bg-current shrink-0" aria-hidden="true" />
    <slot />
  </span>
</template>
