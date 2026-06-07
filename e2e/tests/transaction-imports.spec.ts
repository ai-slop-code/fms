import path from 'node:path'
import { expect, test, type Page } from '@playwright/test'

const revolutSample = path.resolve(process.cwd(), '../specs/trx_samples/revolut_current_account.csv')

const password = 'correct horse battery'

test.describe.configure({ timeout: 90_000 })

function unique(label: string): string {
  return `${label}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
}

async function register(page: Page, userEmail: string): Promise<void> {
  await page.goto('/register')
  await page.getByLabel('Email').fill(userEmail)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Create account' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
}

async function signIn(page: Page, userEmail: string): Promise<void> {
  await page.goto('/login')
  await page.getByLabel('Email').fill(userEmail)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
}

async function createCurrentAccount(page: Page, name: string, bankLabel: string): Promise<void> {
  await page.getByRole('link', { name: 'Products' }).click()
  await page.getByRole('button', { name: 'Add product' }).click()
  await page.getByLabel('Name').fill(name)
  await page.getByLabel('Bank').selectOption({ label: bankLabel })
  await page.getByLabel('Opening balance').fill('0')
  await page.getByRole('button', { name: 'Save' }).click()
}

async function openProduct(page: Page, name: string): Promise<void> {
  await page.getByRole('link', { name: 'Products' }).click()
  const card = page.locator('.ui-card', { hasText: name })
  await expect(card).toBeVisible({ timeout: 60_000 })
  await card.locator('.products__row').click()
  await expect(page.getByRole('heading', { name })).toBeVisible()
}

async function openImportDialog(page: Page, filePath: string) {
  await page.getByRole('button', { name: 'Import file' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()
  await dialog.locator('input[type="file"]').setInputFiles(filePath)
  await dialog.getByRole('button', { name: 'Preview import' }).click()
  return dialog
}

test('imports a supported file into the ledger', async ({ page }) => {
  const email = `${unique('e2e-import')}@example.com`
  const accountName = unique('Revolut')

  await register(page, email)
  await createCurrentAccount(page, accountName, 'Revolut')
  await openProduct(page, accountName)

  const dialog = await openImportDialog(page, revolutSample)
  await expect(dialog.getByText('revolut.current.csv.v1')).toBeVisible({ timeout: 60_000 })
  await expect(dialog.getByRole('button', { name: 'Commit import' })).toBeEnabled()
  await dialog.getByRole('button', { name: 'Commit import' }).click()
  await expect(dialog).toBeHidden({ timeout: 60_000 })

  const importedRow = page.locator('tbody tr').filter({ hasText: "McDonald's" }).first()
  await expect(importedRow).toBeVisible({ timeout: 60_000 })
  await expect(importedRow.getByText('Imported')).toBeVisible()
})

test('re-uploading the same file shows duplicate warnings instead of new imports', async ({ page }) => {
  const email = `${unique('e2e-duplicate')}@example.com`
  const accountName = unique('Revolut')

  await register(page, email)
  await createCurrentAccount(page, accountName, 'Revolut')
  await openProduct(page, accountName)

  const firstDialog = await openImportDialog(page, revolutSample)
  await firstDialog.getByRole('button', { name: 'Commit import' }).click()
  await expect(firstDialog).toBeHidden({ timeout: 60_000 })

  const duplicateDialog = await openImportDialog(page, revolutSample)
  await expect(
    duplicateDialog.getByText('this exact file was already imported for the selected product'),
  ).toBeVisible({ timeout: 60_000 })
  await expect(duplicateDialog.getByText('duplicate').first()).toBeVisible()
})

test('an imported ledger converges to a second authenticated client', async ({ page, browser }) => {
  const email = `${unique('e2e-converge')}@example.com`
  const accountName = unique('Revolut')

  await register(page, email)
  await createCurrentAccount(page, accountName, 'Revolut')
  await openProduct(page, accountName)

  const dialog = await openImportDialog(page, revolutSample)
  await dialog.getByRole('button', { name: 'Commit import' }).click()
  await expect(dialog).toBeHidden({ timeout: 60_000 })

  const ctx2 = await browser.newContext()
  const page2 = await ctx2.newPage()
  await signIn(page2, email)
  await openProduct(page2, accountName)
  const importedRow2 = page2.locator('tbody tr').filter({ hasText: "McDonald's" }).first()
  await expect(importedRow2).toBeVisible({
    timeout: 60_000,
  })
  await expect(importedRow2.getByText('Imported')).toBeVisible()
  await ctx2.close()
})

test('shows a blocking warning for a mismatched product and file', async ({ page }) => {
  const email = `${unique('e2e-mismatch')}@example.com`
  const accountName = unique('Mismatch')

  await register(page, email)
  await createCurrentAccount(page, accountName, 'Slovenská sporiteľňa')
  await openProduct(page, accountName)

  const dialog = await openImportDialog(page, revolutSample)
  await expect(dialog.getByText('detected bank does not match the selected product')).toBeVisible({
    timeout: 60_000,
  })
  await expect(dialog.getByRole('button', { name: 'Commit import' })).toBeDisabled()
  await dialog.getByRole('button', { name: 'Discard preview' }).click()
  await expect(dialog.getByText('Detected format')).toHaveCount(0)
})