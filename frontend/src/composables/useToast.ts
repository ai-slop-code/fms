import { ref } from 'vue'

export type ToastKind = 'info' | 'success' | 'error'

export interface Toast {
  id: number
  kind: ToastKind
  message: string
}

const toasts = ref<Toast[]>([])
let nextId = 1

function push(kind: ToastKind, message: string, timeoutMs = 5000): number {
  const id = nextId++
  toasts.value.push({ id, kind, message })
  if (timeoutMs > 0) {
    setTimeout(() => dismiss(id), timeoutMs)
  }
  return id
}

function dismiss(id: number): void {
  toasts.value = toasts.value.filter((t) => t.id !== id)
}

/**
 * useToast exposes the shared notification queue (house rule §3.3). The same
 * reactive list backs every caller so the UiToast host renders all toasts.
 */
export function useToast() {
  return {
    toasts,
    info: (message: string) => push('info', message),
    success: (message: string) => push('success', message),
    error: (message: string) => push('error', message),
    dismiss,
  }
}
