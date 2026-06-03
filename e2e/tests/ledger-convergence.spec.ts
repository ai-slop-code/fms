import { expect, test } from '@playwright/test'

/**
 * Offline-first ledger convergence (05-products-and-ledger §8): register →
 * create a current account (online) → go offline → add two transactions →
 * reconnect → a second browser context for the same user pulls the op-log and
 * sees the identical ledger.
 *
 * Requires a running backend (e2e/scripts/start-backend.sh) with the built
 * frontend embedded into the binary.
 */
const email = `e2e+ledger+${Date.now()}@example.com`
const password = 'correct horse battery'
const accountName = `Main ${Date.now()}`

async function signIn(page: import('@playwright/test').Page): Promise<void> {
  await page.goto('/login')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
}

test('a manual ledger built offline converges to a second client', async ({
  page,
  context,
  browser,
}) => {
  // Register the first client.
  await page.goto('/register')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Create account' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()

  // Create a current account while online so the bank list loads.
  await page.getByRole('link', { name: 'Products' }).click()
  await page.getByRole('button', { name: 'Add product' }).click()
  await page.getByLabel('Name').fill(accountName)
  await page.getByLabel('Opening balance').fill('100')
  await page.getByRole('button', { name: 'Save' }).click()

  const card = page.locator('.ui-card', { hasText: accountName })
  await expect(card).toBeVisible()
  await card.locator('.products__row').click()
  await expect(page.getByRole('heading', { name: accountName })).toBeVisible()

  // Let the product op push, then drop the network.
  await expect(page.getByText('idle')).toBeVisible({ timeout: 60_000 })
  await context.setOffline(true)

  // Add two transactions fully offline.
  await page.getByRole('button', { name: 'Add transaction' }).click()
  await page.getByLabel('Amount').fill('12.50')
  await page.getByLabel('Counterparty (optional)').fill('Coffee Shop')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Coffee Shop')).toBeVisible()

  await page.getByRole('button', { name: 'Add transaction' }).click()
  await page.getByRole('dialog').getByLabel('Direction').selectOption('in')
  await page.getByLabel('Amount').fill('2000')
  await page.getByLabel('Counterparty (optional)').fill('Acme Salary')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Acme Salary')).toBeVisible()

  // Reconnect and wait for the outbox to drain.
  await context.setOffline(false)
  await expect(page.getByText('idle')).toBeVisible({ timeout: 60_000 })

  // A second, independent client pulls the op-log and sees the same ledger.
  const ctx2 = await browser.newContext()
  const page2 = await ctx2.newPage()
  await signIn(page2)
  await page2.getByRole('link', { name: 'Products' }).click()
  const card2 = page2.locator('.ui-card', { hasText: accountName })
  await expect(card2).toBeVisible({ timeout: 60_000 })
  await card2.locator('.products__row').click()

  await expect(page2.getByText('Coffee Shop')).toBeVisible({ timeout: 60_000 })
  await expect(page2.getByText('Acme Salary')).toBeVisible()

  await ctx2.close()
})
