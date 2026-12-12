<script setup lang="ts">
import { AlertCircle, AlertTriangle, CheckCircle2, Info } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    variant?: 'info' | 'warning' | 'danger' | 'success'
    title?: string
    description?: string
    class?: string
  }>(),
  {
    variant: 'info',
  },
)

const styles: Record<NonNullable<typeof props.variant>, string> = {
  info: 'bg-[var(--ui-accent-soft)] border-[color-mix(in_srgb,var(--ui-accent)_22%,transparent)] text-[var(--ui-text)]',
  warning: 'bg-[var(--ui-warning-soft)] border-[color-mix(in_srgb,var(--ui-warning)_28%,transparent)] text-[var(--ui-text)]',
  danger: 'bg-[var(--ui-danger-soft)] border-[color-mix(in_srgb,var(--ui-danger)_28%,transparent)] text-[var(--ui-danger)]',
  success: 'bg-[var(--ui-success-soft)] border-[color-mix(in_srgb,var(--ui-success)_26%,transparent)] text-[var(--ui-text)]',
}

const iconColor: Record<NonNullable<typeof props.variant>, string> = {
  info: 'text-[var(--ui-accent)]',
  warning: 'text-[var(--ui-warning)]',
  danger: 'text-[var(--ui-danger)]',
  success: 'text-[var(--ui-success)]',
}
</script>

<template>
  <div
    role="alert"
    :class="cn('flex items-start gap-3 rounded-xl border px-4 py-3 text-[13px] leading-relaxed', styles[variant], props.class)"
  >
    <Info v-if="variant === 'info'" :class="cn('size-4 mt-0.5 shrink-0', iconColor[variant])" />
    <AlertTriangle v-else-if="variant === 'warning'" :class="cn('size-4 mt-0.5 shrink-0', iconColor[variant])" />
    <AlertCircle v-else-if="variant === 'danger'" :class="cn('size-4 mt-0.5 shrink-0', iconColor[variant])" />
    <CheckCircle2 v-else :class="cn('size-4 mt-0.5 shrink-0', iconColor[variant])" />
    <div class="min-w-0 flex-1">
      <div v-if="title" class="font-semibold">{{ title }}</div>
      <div v-if="description" class="text-[var(--ui-text-muted)] mt-0.5 break-words">{{ description }}</div>
      <slot />
    </div>
    <div v-if="$slots.action" class="shrink-0">
      <slot name="action" />
    </div>
  </div>
</template>
