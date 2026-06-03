import { expect, test } from '@playwright/test'

/**
 * Offline-first smoke test (spec §9): register → login → go offline → the app
 * shell still renders from Dexie → reconnect → sync status returns to idle.
 *
 * Requires a running backend (e2e/scripts/start-backend.sh) and a built
 * frontend embedded into the binary. Skipped automatically when E2E_BASE_URL
 * is not reachable in CI without a backend.
 */
const email = `e2e+${Date.now()}@example.com`
const password = 'correct horse battery'

test('offline-first shell survives a network drop', async ({ page, context }) => {
  await page.goto('/register')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Create account' }).click()

  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()

  // Wait for the service worker to finish installing (which precaches the app
  // shell) so the offline reload below can be served from cache.
  await page.evaluate(() => navigator.serviceWorker.ready)

  // Drop the network: the shell must keep rendering from the local cache.
  await context.setOffline(true)
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()

  // Reconnect: the sync engine returns to idle.
  await context.setOffline(false)
  await expect(page.getByText('idle')).toBeVisible({ timeout: 60_000 })
})
