import { registerSW } from 'virtual:pwa-register'
import { useToast } from '@/composables/useToast'

/**
 * registerPwa wires the service worker lifecycle (spec §7): it precaches the
 * app shell and surfaces an "update available" toast that reloads on click.
 */
export function registerPwa(): void {
  const { info } = useToast()

  const updateSW = registerSW({
    onNeedRefresh() {
      info('A new version is available — reload to update.')
      // Apply on next tick so the toast is visible; reload finalises the SW.
      void updateSW(true)
    },
    onOfflineReady() {
      info('Ready to work offline.')
    },
  })
}
