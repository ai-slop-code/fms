import { expect, test, type Page } from '@playwright/test'

/**
 * Offline-first mortgage flow (06-loans-and-mortgages §8): register → create a
 * mortgage (online) → set its term and a refix period → compute the schedule →
 * go offline → record an extra repayment → reconnect → the schedule recomputes
 * with a lower outstanding balance, and a second client converges to the same
 * ledger.
 *
 * Requires a running backend (e2e/scripts/start-backend.sh) with the built
 * frontend embedded into the binary.
 */
const email = `e2e+loan+${Date.now()}@example.com`
const password = 'correct horse battery'
const mortgageName = `Home ${Date.now()}`

async function signIn(page: Page): Promise<void> {
  await page.goto('/login')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
}

async function openMortgage(page: Page): Promise<void> {
  await page.getByRole('link', { name: 'Products' }).click()
  const card = page.locator('.ui-card', { hasText: mortgageName })
  await expect(card).toBeVisible({ timeout: 60_000 })
  await card.locator('.products__row').click()
  await expect(page.getByRole('heading', { name: mortgageName })).toBeVisible()
}

/** Strips currency symbols/separators so two like-formatted amounts compare. */
function amount(text: string): number {
  return Number(text.replace(/[^0-9]/g, ''))
}

test('an offline extra repayment lowers the outstanding balance and converges', async ({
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

  // Create a mortgage product while online so the bank list loads.
  await page.getByRole('link', { name: 'Products' }).click()
  await page.getByRole('button', { name: 'Add product' }).click()
  await page.getByLabel('Type').selectOption('mortgage')
  await page.getByLabel('Name').fill(mortgageName)
  await page.getByRole('button', { name: 'Save' }).click()

  await openMortgage(page)

  // Set the loan term (a past start date so part of the term has elapsed).
  await page.getByRole('button', { name: 'Set term' }).click()
  await page.getByLabel('Principal').fill('100000')
  await page.getByLabel('Annual rate % (optional for mortgages)').fill('3')
  await page.getByLabel('Term (months)').fill('240')
  await page.getByLabel('Start date').fill('2020-01-01')
  await page.getByLabel('Payment day (1–28)').fill('1')
  await page.getByRole('button', { name: 'Save' }).click()

  // Add a refix period covering the fixed window.
  await page.getByRole('button', { name: 'Add refix' }).click()
  const refixDialog = page.getByRole('dialog')
  await refixDialog.getByLabel('From date').fill('2020-01-01')
  await refixDialog.getByLabel('To date').fill('2030-01-01')
  await refixDialog.getByLabel('Annual rate %').fill('3')
  await refixDialog.getByRole('button', { name: 'Save' }).click()

  // Let the loan ops push, then reload so the schedule computes server-side.
  await expect(page.getByText('idle')).toBeVisible({ timeout: 60_000 })
  await page.reload()
  const outstandingCard = page.locator('.ui-card', { hasText: 'Outstanding' })
  await expect(outstandingCard).toBeVisible({ timeout: 60_000 })
  const before = amount(await outstandingCard.locator('.ui-money').innerText())
  expect(before).toBeGreaterThan(0)

  // Go offline and record an extra repayment (all principal).
  await context.setOffline(true)
  await page.getByRole('button', { name: 'Record payment' }).click()
  const payDialog = page.getByRole('dialog')
  await payDialog.getByText('Extra repayment (all principal)').click()
  await payDialog.getByLabel('Principal', { exact: true }).fill('20000')
  await payDialog.getByRole('button', { name: 'Record' }).click()
  await expect(payDialog).toBeHidden()
  await expect(page.getByRole('cell', { name: 'Extra', exact: true })).toBeVisible()

  // Reconnect, let the outbox drain, then reload to recompute the schedule.
  await context.setOffline(false)
  await expect(page.getByText('idle')).toBeVisible({ timeout: 60_000 })
  await page.reload()
  await expect(outstandingCard).toBeVisible({ timeout: 60_000 })
  await expect
    .poll(async () => amount(await outstandingCard.locator('.ui-money').innerText()), {
      timeout: 60_000,
    })
    .toBeLessThan(before)

  // A second, independent client converges to the same loan ledger.
  const ctx2 = await browser.newContext()
  const page2 = await ctx2.newPage()
  await signIn(page2)
  await openMortgage(page2)
  await expect(page2.getByRole('cell', { name: 'Extra', exact: true })).toBeVisible({
    timeout: 60_000,
  })
  const outstanding2 = page2.locator('.ui-card', { hasText: 'Outstanding' })
  await expect(outstanding2).toBeVisible({ timeout: 60_000 })

  await ctx2.close()
})
