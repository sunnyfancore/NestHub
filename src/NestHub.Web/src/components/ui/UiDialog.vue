<script setup lang="ts">
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from 'reka-ui'
import { X } from 'lucide-vue-next'
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    description?: string
    maxWidth?: string
    closeOnBackdrop?: boolean
    closeOnEscape?: boolean
    showClose?: boolean
    preventClose?: boolean
    class?: string
  }>(),
  {
    maxWidth: '520px',
    closeOnBackdrop: true,
    closeOnEscape: true,
    showClose: true,
    preventClose: false,
  },
)

const emit = defineEmits<{
  'update:open': [value: boolean]
}>()

function handleOpenChange(value: boolean) {
  if (!value && props.preventClose) return
  emit('update:open', value)
}

function handleInteractOutside(event: Event) {
  if (props.preventClose || !props.closeOnBackdrop) {
    event.preventDefault()
  }
}

function handleEscape(event: Event) {
  if (props.preventClose || !props.closeOnEscape) {
    event.preventDefault()
  }
}
</script>

<template>
  <DialogRoot :open="open" @update:open="handleOpenChange">
    <DialogPortal>
      <DialogOverlay
        class="fixed inset-0 z-[1000] bg-[var(--ui-scrim)] backdrop-blur-[2px] animate-[ui-fade-in_150ms_ease-out]"
      />
      <DialogContent
        :style="{ '--ui-dialog-max-w': maxWidth }"
        :class="
          cn(
            'fixed inset-x-0 bottom-0 z-[1001] flex max-h-[92dvh] w-full flex-col overflow-hidden rounded-t-2xl border-t border-[var(--ui-border)] bg-[var(--ui-bg)] text-[var(--ui-text)] shadow-2xl focus:outline-none animate-[ui-sheet-in_200ms_cubic-bezier(0.2,0.8,0.2,1)]',
            'sm:inset-auto sm:left-1/2 sm:top-1/2 sm:max-h-[88dvh] sm:w-[calc(100vw-2rem)] sm:max-w-[var(--ui-dialog-max-w)] sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-2xl sm:border sm:animate-[ui-dialog-in_180ms_cubic-bezier(0.2,0.8,0.2,1)]',
            props.class,
          )
        "
        @interact-outside="handleInteractOutside"
        @escape-key-down="handleEscape"
      >
        <div class="mx-auto mt-2.5 h-1 w-10 shrink-0 rounded-full bg-[var(--ui-border-strong)] sm:hidden" aria-hidden="true" />

        <div class="flex items-start justify-between gap-4 border-b border-[var(--ui-border)] px-4 py-3.5 sm:px-5 sm:py-4 shrink-0">
          <div class="min-w-0">
            <DialogTitle class="m-0 text-base font-semibold tracking-tight text-[var(--ui-text)]">
              {{ title }}
            </DialogTitle>
            <DialogDescription v-if="description" class="m-0 mt-1 text-[13px] text-[var(--ui-text-muted)]">
              {{ description }}
            </DialogDescription>
          </div>
          <DialogClose
            v-if="showClose && !preventClose"
            aria-label="关闭对话框"
            class="inline-flex size-8 sm:size-7 shrink-0 items-center justify-center rounded-lg text-[var(--ui-text-subtle)] transition-colors hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]"
          >
            <X class="size-4" />
          </DialogClose>
        </div>

        <div class="flex-1 overflow-y-auto overscroll-contain px-4 py-4 sm:px-5">
          <slot />
        </div>

        <div
          v-if="$slots.footer"
          class="flex flex-wrap items-center justify-end gap-2.5 border-t border-[var(--ui-border)] bg-[var(--ui-subtle)]/50 px-4 pb-[calc(0.875rem+env(safe-area-inset-bottom,0px))] pt-3 sm:px-5 sm:py-3.5 shrink-0"
        >
          <slot name="footer" />
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
