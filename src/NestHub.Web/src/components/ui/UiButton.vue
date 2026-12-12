<script setup lang="ts">
import { computed } from 'vue'
import { Loader2 } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger' | 'danger-outline'
    size?: 'xs' | 'sm' | 'md' | 'lg' | 'icon'
    type?: 'button' | 'submit' | 'reset'
    loading?: boolean
    disabled?: boolean
    class?: string
  }>(),
  {
    variant: 'outline',
    size: 'md',
    type: 'button',
    loading: false,
    disabled: false,
  },
)

const variantClasses: Record<NonNullable<typeof props.variant>, string> = {
  primary:
    'bg-[var(--ui-accent)] text-[var(--ui-accent-fg)] border border-transparent shadow-xs hover:bg-[var(--ui-accent-hover)]',
  secondary:
    'bg-[var(--ui-subtle)] text-[var(--ui-text)] border border-transparent hover:bg-[var(--ui-hover)]',
  outline:
    'bg-[var(--ui-bg)] text-[var(--ui-text)] border border-[var(--ui-border)] shadow-xs hover:bg-[var(--ui-hover)] hover:border-[var(--ui-border-strong)]',
  ghost:
    'bg-transparent text-[var(--ui-text-muted)] border border-transparent hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)]',
  danger:
    'bg-[var(--ui-danger-bg,var(--ui-danger))] text-[var(--ui-danger-fg,#ffffff)] border border-transparent shadow-xs hover:opacity-92',
  'danger-outline':
    'bg-[var(--ui-bg)] text-[var(--ui-danger)] border border-[color-mix(in_srgb,var(--ui-danger)_30%,transparent)] hover:bg-[var(--ui-danger-soft)]',
}

const sizeClasses: Record<NonNullable<typeof props.size>, string> = {
  xs: 'h-7 px-2.5 text-xs gap-1.5 rounded-md',
  sm: 'h-8 px-3 text-[13px] gap-1.5 rounded-lg',
  md: 'h-9 px-3.5 text-sm gap-2 rounded-lg',
  lg: 'h-10 px-4 text-sm gap-2 rounded-lg',
  icon: 'h-8 w-8 p-0 rounded-lg',
}

const classes = computed(() =>
  cn(
    'inline-flex items-center justify-center font-medium whitespace-nowrap select-none cursor-pointer transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] disabled:opacity-50 disabled:pointer-events-none',
    variantClasses[props.variant],
    sizeClasses[props.size],
    props.class,
  ),
)
</script>

<template>
  <button :type="type" :disabled="disabled || loading" :aria-busy="loading || undefined" :class="classes">
    <Loader2 v-if="loading" class="size-4 shrink-0 animate-spin" aria-hidden="true" />
    <slot />
  </button>
</template>
