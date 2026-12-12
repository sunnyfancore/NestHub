<script setup lang="ts">
import { CheckboxIndicator, CheckboxRoot } from 'reka-ui'
import { Check } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    modelValue?: boolean
    disabled?: boolean
    label?: string
    class?: string
  }>(),
  {
    modelValue: false,
    disabled: false,
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
}>()
</script>

<template>
  <label :class="cn('inline-flex items-center gap-2 select-none text-sm text-[var(--ui-text)]', disabled ? 'opacity-55 cursor-not-allowed' : 'cursor-pointer', props.class)">
    <CheckboxRoot
      :model-value="modelValue"
      :disabled="disabled"
      class="flex size-4.5 shrink-0 items-center justify-center rounded-md border border-[var(--ui-border-strong)] bg-[var(--ui-bg)] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] data-[state=checked]:border-[var(--ui-accent)] data-[state=checked]:bg-[var(--ui-accent)] data-[state=checked]:text-[var(--ui-accent-fg)] cursor-pointer disabled:cursor-not-allowed"
      @update:model-value="emit('update:modelValue', $event === true)"
    >
      <CheckboxIndicator class="flex items-center justify-center">
        <Check class="size-3 stroke-[2.6]" />
      </CheckboxIndicator>
    </CheckboxRoot>
    <span v-if="label || $slots.default"><slot>{{ label }}</slot></span>
  </label>
</template>
