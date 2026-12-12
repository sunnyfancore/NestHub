<script setup lang="ts">
import { computed } from 'vue'
import {
  SelectContent,
  SelectItem,
  SelectItemIndicator,
  SelectItemText,
  SelectPortal,
  SelectRoot,
  SelectTrigger,
  SelectValue,
  SelectViewport,
} from 'reka-ui'
import { Check, ChevronDown, X } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

export interface UiSelectOption {
  label: string
  value: string | number
  disabled?: boolean
}

const props = withDefaults(
  defineProps<{
    modelValue?: string | number | null
    options: readonly UiSelectOption[]
    placeholder?: string
    clearable?: boolean
    disabled?: boolean
    size?: 'sm' | 'md'
    ariaLabel?: string
    class?: string
  }>(),
  {
    modelValue: '',
    placeholder: '请选择',
    size: 'md',
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
  change: [value: string]
}>()

const internalValue = computed({
  get() {
    if (props.modelValue === undefined || props.modelValue === null || props.modelValue === '') {
      return undefined
    }
    return String(props.modelValue)
  },
  set(val: string | undefined) {
    const next = val ?? ''
    emit('update:modelValue', next)
    emit('change', next)
  },
})

const selectedLabel = computed(() => {
  if (internalValue.value === undefined) return ''
  return props.options.find((opt) => String(opt.value) === internalValue.value)?.label ?? ''
})

function clear(event: MouseEvent) {
  event.stopPropagation()
  event.preventDefault()
  internalValue.value = undefined
}
</script>

<template>
  <div :class="cn('relative inline-flex w-full items-center', props.class)">
    <SelectRoot v-model="internalValue" :disabled="disabled">
      <SelectTrigger
        :aria-label="ariaLabel || placeholder"
        :class="
          cn(
            'flex w-full items-center justify-between gap-2 rounded-lg border border-[var(--ui-border)] bg-[var(--ui-bg)] px-3 text-left text-[var(--ui-text)] shadow-2xs transition-colors duration-150 hover:border-[var(--ui-border-strong)] focus:outline-none focus:border-[var(--ui-accent)] focus:ring-2 focus:ring-[var(--ui-ring)] disabled:opacity-55 disabled:cursor-not-allowed cursor-pointer',
            size === 'sm' ? 'h-8 text-[13px]' : 'h-9 text-sm',
            clearable && selectedLabel && 'pr-12',
          )
        "
      >
        <SelectValue :placeholder="placeholder" class="truncate data-[placeholder]:text-[var(--ui-text-subtle)]">
          {{ selectedLabel || placeholder }}
        </SelectValue>
        <ChevronDown class="size-4 shrink-0 text-[var(--ui-text-subtle)]" />
      </SelectTrigger>

      <SelectPortal>
        <SelectContent
          position="popper"
          :side-offset="5"
          class="z-[1100] max-h-72 min-w-[var(--reka-select-trigger-width)] overflow-hidden rounded-xl border border-[var(--ui-border)] bg-[var(--ui-bg)] text-[var(--ui-text)] shadow-xl animate-[ui-popover-in_140ms_ease-out]"
        >
          <SelectViewport class="p-1">
            <SelectItem
              v-for="opt in options"
              :key="String(opt.value)"
              :value="String(opt.value)"
              :disabled="opt.disabled"
              class="relative flex w-full cursor-pointer select-none items-center rounded-lg py-2 pl-8 pr-3 text-sm outline-none transition-colors data-[highlighted]:bg-[var(--ui-hover)] data-[state=checked]:font-medium data-[state=checked]:text-[var(--ui-accent)] data-[disabled]:opacity-40 data-[disabled]:pointer-events-none"
            >
              <span class="absolute left-2.5 flex size-4 items-center justify-center">
                <SelectItemIndicator>
                  <Check class="size-3.5 text-[var(--ui-accent)]" />
                </SelectItemIndicator>
              </span>
              <SelectItemText>{{ opt.label }}</SelectItemText>
            </SelectItem>
            <div v-if="!options.length" class="px-3 py-4 text-center text-xs text-[var(--ui-text-subtle)]">
              暂无可选项
            </div>
          </SelectViewport>
        </SelectContent>
      </SelectPortal>
    </SelectRoot>

    <button
      v-if="clearable && selectedLabel && !disabled"
      type="button"
      aria-label="清除选择"
      class="absolute right-8 inline-flex size-5 items-center justify-center rounded-md text-[var(--ui-text-subtle)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] cursor-pointer"
      @click="clear"
    >
      <X class="size-3.5" />
    </button>
  </div>
</template>
