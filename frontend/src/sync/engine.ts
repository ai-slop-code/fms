import { readonly, ref } from 'vue'
import { ApiRequestError } from '@/api/http'
import { resetInflight } from './outbox'
import { pull, push } from './client'

export type SyncStatus = 'idle' | 'syncing' | 'offline' | 'error'

const status = ref<SyncStatus>('idle')
let running = false
let intervalId: ReturnType<typeof setInterval> | null = null

/** Reactive, read-only sync status for the UI (spec §4.2). */
export const syncStatus = readonly(status)

/**
 * runOnce executes one push+pull cycle. It is safe to call concurrently: a
 * second call while one is in flight is ignored.
 */
export async function runOnce(): Promise<void> {
  if (running) return
  if (typeof navigator !== 'undefined' && navigator.onLine === false) {
    status.value = 'offline'
    return
  }

  running = true
  status.value = 'syncing'
  try {
    await push()
    await pull()
    status.value = 'idle'
  } catch (e) {
    // A failed batch must not strand rows in `inflight`.
    await resetInflight().catch(() => undefined)
    status.value = e instanceof ApiRequestError && e.status === 0 ? 'offline' : 'error'
  } finally {
    running = false
  }
}

function onOnline() {
  void runOnce()
}

function onFocus() {
  void runOnce()
}

/**
 * start wires the sync triggers (spec §4.2): app focus, the `online` event and
 * a periodic interval. Returns a stop function that removes them.
 */
export function start(intervalMs = 30_000): () => void {
  window.addEventListener('online', onOnline)
  window.addEventListener('focus', onFocus)
  intervalId = setInterval(() => void runOnce(), intervalMs)
  void runOnce()

  return () => {
    window.removeEventListener('online', onOnline)
    window.removeEventListener('focus', onFocus)
    if (intervalId !== null) {
      clearInterval(intervalId)
      intervalId = null
    }
  }
}

/** Trigger a sync immediately after a local write (spec §4.2). */
export function triggerAfterWrite(): void {
  void runOnce()
}
