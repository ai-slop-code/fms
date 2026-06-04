import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/sync/engine', () => ({ triggerAfterWrite: vi.fn() }))

import { db, type TransactionRow } from '@/db/db'
import { registerDomainProjectors } from '@/sync/projectors'
import { clearProjectors } from '@/sync/registry'
import { useLedgerStore, type TransactionInput } from './useLedgerStore'

function tx(overrides: Partial<TransactionRow>): TransactionRow {
  return {
    uuid: crypto.randomUUID(),
    product_uuid: 'p1',
    booked_at: '2024-06-01T00:00:00Z',
    direction: 'out',
    amount_cents: 100,
    currency: 'EUR',
    status: 'posted',
    fee_cents: 0,
    source: 'manual',
    deleted: 0,
    updated_at: '2024-06-01T00:00:00Z',
    ...overrides,
  }
}

describe('useLedgerStore', () => {
  beforeEach(async () => {
    setActivePinia(createPinia())
    await db.outbox.clear()
    await db.meta.clear()
    await db.transactions.clear()
    clearProjectors()
    registerDomainProjectors()
    vi.clearAllMocks()
  })

  it('orders newest-first and applies direction/status/text filters', () => {
    const store = useLedgerStore()
    store.transactions = [
      tx({ booked_at: '2024-06-01T00:00:00Z', direction: 'out', counterparty: 'Rent' }),
      tx({ booked_at: '2024-06-10T00:00:00Z', direction: 'in', counterparty: 'Salary' }),
      tx({
        booked_at: '2024-06-05T00:00:00Z',
        direction: 'out',
        status: 'pending',
        counterparty: 'Coffee',
      }),
    ]

    // Default: newest-first across all rows.
    expect(store.filtered.map((t) => t.booked_at.slice(0, 10))).toEqual([
      '2024-06-10',
      '2024-06-05',
      '2024-06-01',
    ])

    store.filters.direction = 'out'
    expect(store.filtered).toHaveLength(2)
    expect(store.filtered.every((t) => t.direction === 'out')).toBe(true)

    store.filters.status = 'pending'
    expect(store.filtered).toHaveLength(1)
    expect(store.filtered[0].counterparty).toBe('Coffee')

    store.filters.status = ''
    store.filters.search = 'coff'
    expect(store.filtered).toHaveLength(1)
    expect(store.filtered[0].counterparty).toBe('Coffee')
  })

  it('addTransaction appends an op and writes an optimistic row', async () => {
    const store = useLedgerStore()
    const input: TransactionInput = {
      product_uuid: 'p1',
      booked_at: '2024-06-01T00:00:00Z',
      direction: 'out',
      amount_cents: 250,
      currency: 'EUR',
      status: 'posted',
      fee_cents: 0,
    }
    const uuid = await store.addTransaction(input)

    const row = await db.transactions.get(uuid)
    expect(row?.amount_cents).toBe(250)
    expect(row?.deleted).toBe(0)

    const ops = await db.outbox.toArray()
    expect(ops).toHaveLength(1)
    expect(ops[0].entity_kind).toBe('transaction')
    expect(ops[0].op_type).toBe('create')
  })
})
