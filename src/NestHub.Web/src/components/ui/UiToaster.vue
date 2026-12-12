<script setup lang="ts">
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from 'lucide-vue-next'
import { useFeedbackState } from '@/composables/useFeedback'
import UiButton from './UiButton.vue'
import UiDialog from './UiDialog.vue'

const { toasts, confirmState, dismissToast, resolveConfirm } = useFeedbackState()
</script>

<template>
  <Teleport to="body">
    <div
      class="pointer-events-none fixed right-4 top-4 z-[1200] flex w-[min(360px,calc(100vw-2rem))] flex-col gap-2"
      aria-live="polite"
    >
      <TransitionGroup
        enter-active-class="transition duration-200 ease-out"
        enter-from-class="opacity-0 translate-x-4 scale-95"
        enter-to-class="opacity-100 translate-x-0 scale-100"
        leave-active-class="transition duration-150 ease-in"
        leave-from-class="opacity-100 translate-x-0 scale-100"
        leave-to-class="opacity-0 translate-x-4 scale-95"
      >
        <div
          v-for="item in toasts"
          :key="item.id"
          role="status"
          class="pointer-events-auto flex items-start gap-2.5 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-bg)] px-3.5 py-3 text-[13px] text-[var(--ui-text)] shadow-lg"
        >
          <CheckCircle2 v-if="item.variant === 'success'" class="size-4 mt-0.5 shrink-0 text-[var(--ui-success)]" />
          <AlertCircle v-else-if="item.variant === 'error'" class="size-4 mt-0.5 shrink-0 text-[var(--ui-danger)]" />
          <AlertTriangle v-else-if="item.variant === 'warning'" class="size-4 mt-0.5 shrink-0 text-[var(--ui-warning)]" />
          <Info v-else class="size-4 mt-0.5 shrink-0 text-[var(--ui-accent)]" />
          <span class="min-w-0 flex-1 leading-snug break-words">{{ item.message }}</span>
          <button
            type="button"
            aria-label="关闭通知"
            class="inline-flex size-5 shrink-0 items-center justify-center rounded-md text-[var(--ui-text-subtle)] hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] cursor-pointer"
            @click="dismissToast(item.id)"
          >
            <X class="size-3.5" />
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>

  <UiDialog
    :open="confirmState.open"
    :title="confirmState.title"
    max-width="420px"
    @update:open="(val) => { if (!val) resolveConfirm(false) }"
  >
    <p class="m-0 text-sm leading-relaxed text-[var(--ui-text-muted)]">
      {{ confirmState.message }}
    </p>
    <template #footer>
      <UiButton variant="outline" @click="resolveConfirm(false)">
        {{ confirmState.cancelText || '取消' }}
      </UiButton>
      <UiButton
        :variant="confirmState.variant === 'danger' ? 'danger' : 'primary'"
        @click="resolveConfirm(true)"
      >
        {{ confirmState.confirmText || '确认' }}
      </UiButton>
    </template>
  </UiDialog>
</template>
