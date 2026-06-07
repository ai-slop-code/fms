import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ api: vi.fn() }))

vi.mock('./http', () => ({ api: mocks.api }))

import {
  commitTransactionImport,
  discardTransactionImport,
  getTransactionImport,
  listTransactionImports,
  patchTransactionImportRow,
  previewTransactionImport,
  resetTransactionImportRow,
} from './imports'

describe('imports api', () => {
  beforeEach(() => {
    mocks.api.mockReset()
  })

  it('posts multipart preview requests through the shared api helper', async () => {
    const formData = new FormData()
    mocks.api.mockResolvedValue({ run: { uuid: 'run-1' } })

    await previewTransactionImport(formData)

    expect(mocks.api).toHaveBeenCalledWith('/imports/transactions', {
      method: 'POST',
      body: formData,
    })
  })

  it('fetches one run page with explicit pagination params', async () => {
    mocks.api.mockResolvedValue({ run: { uuid: 'run-1' }, rows: [], page: 2, page_size: 50 })

    await getTransactionImport('run with spaces', 2, 50)

    expect(mocks.api).toHaveBeenCalledWith(
      '/imports/transactions/run%20with%20spaces?page=2&page_size=50',
    )
  })

  it('commits and discards runs with post requests', async () => {
    mocks.api.mockResolvedValue({ run: { uuid: 'run-1' } })

    await commitTransactionImport('run-1')
    await discardTransactionImport('run-1')

    expect(mocks.api).toHaveBeenNthCalledWith(1, '/imports/transactions/run-1/commit', {
      method: 'POST',
      body: JSON.stringify({}),
    })
    expect(mocks.api).toHaveBeenNthCalledWith(2, '/imports/transactions/run-1/discard', {
      method: 'POST',
      body: JSON.stringify({}),
    })
  })

  it('patches and resets staged rows', async () => {
    mocks.api.mockResolvedValue({ run: { uuid: 'run-1' }, rows: [], page: 1, page_size: 100 })

    await patchTransactionImportRow('run 1', 7, { counterparty: 'Merchant' })
    await resetTransactionImportRow('run 1', 7)

    expect(mocks.api).toHaveBeenNthCalledWith(1, '/imports/transactions/run%201/rows/7', {
      method: 'PATCH',
      body: JSON.stringify({ counterparty: 'Merchant' }),
    })
    expect(mocks.api).toHaveBeenNthCalledWith(2, '/imports/transactions/run%201/rows/7/reset', {
      method: 'POST',
      body: JSON.stringify({}),
    })
  })

  it('unwraps the run list and optionally scopes history by product', async () => {
    mocks.api.mockResolvedValueOnce({ runs: [{ uuid: 'run-1' }] })
    await expect(listTransactionImports()).resolves.toEqual([{ uuid: 'run-1' }])

    mocks.api.mockResolvedValueOnce({ runs: [{ uuid: 'run-2' }] })
    await expect(listTransactionImports('product-1')).resolves.toEqual([{ uuid: 'run-2' }])

    expect(mocks.api).toHaveBeenNthCalledWith(1, '/imports/transactions/history')
    expect(mocks.api).toHaveBeenNthCalledWith(
      2,
      '/imports/transactions/history?product_uuid=product-1',
    )
  })
})
