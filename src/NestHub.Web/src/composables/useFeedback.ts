import { readonly, ref } from 'vue'

export type ToastVariant = 'success' | 'error' | 'warning' | 'info'

export interface ToastItem {
  id: number
  message: string
  variant: ToastVariant
}

export interface ConfirmOptions {
  title: string
  message: string
  confirmText?: string
  cancelText?: string
  variant?: 'danger' | 'warning' | 'default'
}

interface ConfirmState extends ConfirmOptions {
  open: boolean
}

let toastSeq = 0
const toasts = ref<ToastItem[]>([])
const timers = new Map<number, ReturnType<typeof setTimeout>>()

const confirmState = ref<ConfirmState>({
  open: false,
  title: '',
  message: '',
  confirmText: '确认',
  cancelText: '取消',
  variant: 'default',
})

let confirmResolver: ((result: boolean) => void) | null = null

export function dismissToast(id: number) {
  const timer = timers.get(id)
  if (timer) {
    clearTimeout(timer)
    timers.delete(id)
  }
  toasts.value = toasts.value.filter((item) => item.id !== id)
}

export function pushToast(message: string, variant: ToastVariant = 'info', duration = 3200) {
  const id = ++toastSeq
  toasts.value = [...toasts.value.slice(-4), { id, message, variant }]
  if (duration > 0) {
    timers.set(
      id,
      setTimeout(() => dismissToast(id), duration),
    )
  }
  return id
}

export const toast = {
  success: (message: string) => pushToast(message, 'success', 2800),
  error: (message: string) => pushToast(message, 'error', 4200),
  warning: (message: string) => pushToast(message, 'warning', 3500),
  info: (message: string) => pushToast(message, 'info', 3000),
}

export function confirmDialog(options: ConfirmOptions): Promise<boolean> {
  if (confirmResolver) {
    confirmResolver(false)
    confirmResolver = null
  }
  confirmState.value = {
    open: true,
    title: options.title,
    message: options.message,
    confirmText: options.confirmText || '确认',
    cancelText: options.cancelText || '取消',
    variant: options.variant || 'default',
  }
  return new Promise<boolean>((resolve) => {
    confirmResolver = resolve
  })
}

export function resolveConfirm(result: boolean) {
  confirmState.value.open = false
  const resolver = confirmResolver
  confirmResolver = null
  resolver?.(result)
}

export function useFeedbackState() {
  return {
    toasts: readonly(toasts),
    confirmState,
    dismissToast,
    resolveConfirm,
  }
}

export async function notifySuccess(message: string) {
  toast.success(message)
}
export async function notifyError(message: string) {
  toast.error(message)
}
export async function notifyWarning(message: string) {
  toast.warning(message)
}
export async function notifyInfo(message: string) {
  toast.info(message)
}
export function confirmDanger(message: string, title: string, confirmButtonText = '确认') {
  return confirmDialog({
    title,
    message,
    confirmText: confirmButtonText,
    cancelText: '取消',
    variant: 'danger',
  })
}
