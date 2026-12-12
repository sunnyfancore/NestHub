<script setup lang="ts">
import { computed, ref } from 'vue'
import { Eye, EyeOff, X } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    modelValue?: string | number | null
    type?: string
    placeholder?: string
    disabled?: boolean
    clearable?: boolean
    showPassword?: boolean
    maxlength?: number
    min?: number
    max?: number
    step?: number
    autocomplete?: string
    ariaLabel?: string
    id?: string
    size?: 'sm' | 'md'
    class?: string
  }>(),
  {
    modelValue: '',
    type: 'text',
    size: 'md',
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
  clear: []
  enter: [event: KeyboardEvent]
}>()

const passwordVisible = ref(false)
const inputType = computed(() => {
  if (props.showPassword && props.type === 'password') {
    return passwordVisible.value ? 'text' : 'password'
  }
  return props.type
})

const hasValue = computed(() => props.modelValue !== undefined && props.modelValue !== null && String(props.modelValue).length > 0)

function onInput(event: Event) {
  emit('update:modelValue', (event.target as HTMLInputElement).value)
}

function handleClear() {
  emit('update:modelValue', '')
  emit('clear')
}
</script>

<template>
  <div
    :class="
      cn(
        'group relative flex items-center w-full rounded-lg border border-[var(--ui-border)] bg-[var(--ui-bg)] text-[var(--ui-text)] shadow-2xs transition-colors duration-150 focus-within:border-[var(--ui-accent)] focus-within:ring-2 focus-within:ring-[var(--ui-ring)]',
        size === 'sm' ? 'h-8 text-[13px]' : 'h-9 text-sm',
        disabled && 'opacity-55 pointer-events-none bg-[var(--ui-subtle)]',
        props.class,
      )
    "
  >
    <span v-if="$slots.prefix" class="pl-2.5 text-[var(--ui-text-subtle)] inline-flex items-center shrink-0">
      <slot name="prefix" />
    </span>
    <input
      :id="id"
      :type="inputType"
      :value="modelValue ?? ''"
      :placeholder="placeholder"
      :disabled="disabled"
      :maxlength="maxlength"
      :min="min"
      :max="max"
      :step="step"
      :autocomplete="autocomplete"
      :aria-label="ariaLabel"
      class="w-full h-full bg-transparent px-3 text-inherit placeholder:text-[var(--ui-text-subtle)] focus:outline-none min-w-0"
      :class="{ 'pl-2': $slots.prefix, 'pr-2': clearable || showPassword || $slots.suffix }"
      @input="onInput"
      @keydown.enter="emit('enter', $event)"
    />
    <button
      v-if="clearable && hasValue && !disabled"
      type="button"
      aria-label="清除"
      class="mr-1.5 inline-flex size-5 items-center justify-center rounded-md text-[var(--ui-text-subtle)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] cursor-pointer shrink-0"
      @click="handleClear"
    >
      <X class="size-3.5" />
    </button>
    <button
      v-if="showPassword && type === 'password' && !disabled"
      type="button"
      :aria-label="passwordVisible ? '隐藏密码' : '显示密码'"
      class="mr-2 inline-flex size-6 items-center justify-center rounded-md text-[var(--ui-text-subtle)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] cursor-pointer shrink-0"
      @click="passwordVisible = !passwordVisible"
    >
      <EyeOff v-if="passwordVisible" class="size-4" />
      <Eye v-else class="size-4" />
    </button>
    <span v-if="$slots.suffix" class="pr-2.5 text-[var(--ui-text-subtle)] inline-flex items-center shrink-0">
      <slot name="suffix" />
    </span>
  </div>
</template>
