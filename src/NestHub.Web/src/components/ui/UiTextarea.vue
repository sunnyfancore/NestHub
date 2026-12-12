<script setup lang="ts">
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    modelValue?: string | null
    rows?: number
    placeholder?: string
    disabled?: boolean
    maxlength?: number
    mono?: boolean
    id?: string
    class?: string
  }>(),
  {
    modelValue: '',
    rows: 3,
    mono: false,
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
}>()
</script>

<template>
  <textarea
    :id="id"
    :rows="rows"
    :value="modelValue ?? ''"
    :placeholder="placeholder"
    :disabled="disabled"
    :maxlength="maxlength"
    :class="
      cn(
        'w-full rounded-lg border border-[var(--ui-border)] bg-[var(--ui-bg)] px-3 py-2 text-sm text-[var(--ui-text)] placeholder:text-[var(--ui-text-subtle)] shadow-2xs transition-colors duration-150 focus:outline-none focus:border-[var(--ui-accent)] focus:ring-2 focus:ring-[var(--ui-ring)] disabled:opacity-55 disabled:bg-[var(--ui-subtle)] resize-y',
        mono && 'font-mono text-xs leading-relaxed',
        props.class,
      )
    "
    @input="emit('update:modelValue', ($event.target as HTMLTextAreaElement).value)"
  />
</template>
