<script setup lang="ts">
import { SwitchRoot, SwitchThumb } from 'reka-ui'
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    modelValue?: boolean
    disabled?: boolean
    label?: string
    activeText?: string
    inactiveText?: string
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
  <label :class="cn('inline-flex items-center gap-2.5 select-none', disabled ? 'opacity-55 cursor-not-allowed' : 'cursor-pointer', props.class)">
    <SwitchRoot
      :model-value="modelValue"
      :disabled="disabled"
      class="peer inline-flex h-5.5 w-10 shrink-0 items-center rounded-full border-2 border-transparent bg-[var(--ui-border-strong)] transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] data-[state=checked]:bg-[var(--ui-accent)] cursor-pointer disabled:cursor-not-allowed"
      @update:model-value="emit('update:modelValue', $event)"
    >
      <SwitchThumb
        class="pointer-events-none block size-4 rounded-full bg-white shadow-sm transition-transform duration-150 translate-x-0.5 data-[state=checked]:translate-x-[18px]"
      />
    </SwitchRoot>
    <span v-if="label || activeText || inactiveText" class="text-sm text-[var(--ui-text-muted)]">
      {{ label || (modelValue ? activeText : inactiveText) }}
    </span>
  </label>
</template>
