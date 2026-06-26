import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/sync/engine', () => ({ triggerAfterWrite: vi.fn() }))
vi.mock('@/api/loans', () => ({ fetchLoanSchedule: vi.fn() }))

import { ApiRequestError } from '@/api/http'
import { db } from '@/db/db'
import { registerDomainProjectors } from '@/sync/projectors'
import { clearProjectors, getProjector } from '@/sync/registry'
import { fetchLoanSchedule, type LoanSchedule } from '@/api/loans'
import { useLoansStore, type RefixInput } from './useLoansStore'

const refixInput: RefixInput = {
  product_uuid: 'm1',
  from_date: '2026-01-01',
  to_date: '2031-01-01',
  annual_rate_bps: 300,
}

const sampleSchedule: LoanSchedule = {
  summary: {
    original_principal_cents: 12000000,
    monthly_payment_cents: 63265,
    payoff_date: '2046-01-15',
    total_interest_cents: 5000000,
    current_outstanding_cents: 9000000,
    current_rate_bps: 300,
    average_rate_bps: 450,
    next_installment_date: '2026-02-15',
    current_refix_end_date: '2031-01-01',
  },
  rows: [],
  refix_overview: [],
}

describe('useLoansStore', () => {
  beforeEach(async () => {
    setActivePinia(createPinia())
    await db.outbox.clear()
    await db.meta.clear()
    await db.loan_terms.clear()
    await db.loan_refix_periods.clear()
    clearProjectors()
    registerDomainProjectors()
    vi.clearAllMocks()
  })

  it('setTerm appends a loan_term op and writes an optimistic row', async () => {
    const store = useLoansStore()
    const uuid = await store.setTerm({
      product_uuid: 'm1',
      principal_cents: 12000000,
      annual_rate_bps: 300,
      term_months: 240,
      start_date: '2026-01-01',
      amortization: 'annuity',
      payment_day: 15,
    })

    const row = await db.loan_terms.get(uuid)
    expect(row?.product_uuid).toBe('m1')
    expect(row?.term_months).toBe(240)

    const ops = await db.outbox.toArray()
    expect(ops).toHaveLength(1)
    expect(ops[0].entity_kind).toBe('loan_term')
    expect(ops[0].op_type).toBe('create')
  })

  it('addRefix optimistically writes, and rollback removes the row on rejection', async () => {
    const store = useLoansStore()
    const uuid = await store.addRefix(refixInput)

    expect((await db.loan_refix_periods.get(uuid))?.annual_rate_bps).toBe(300)

    const op = (await db.outbox.toArray())[0]
    const projector = getProjector('loan_refix')!
    await projector.rollback({
      op_id: op.op_id,
      entity_uuid: uuid,
      op_type: 'create',
      entity_kind: 'loan_refix',
      device_uuid: 'd',
      hlc: op.hlc,
      payload: {},
    })

    expect(await db.loan_refix_periods.get(uuid)).toBeUndefined()
  })

  it('editRefix rolls back to the prior state on rejection', async () => {
    const store = useLoansStore()
    const uuid = await store.addRefix(refixInput)
    await store.editRefix(uuid, { annual_rate_bps: 600 })

    expect((await db.loan_refix_periods.get(uuid))?.annual_rate_bps).toBe(600)

    const editOp = (await db.outbox.toArray()).find((o) => o.op_type === 'update')!
    const projector = getProjector('loan_refix')!
    await projector.rollback({
      op_id: editOp.op_id,
      entity_uuid: uuid,
      op_type: 'update',
      entity_kind: 'loan_refix',
      device_uuid: 'd',
      hlc: editOp.hlc,
      payload: {},
    })

    expect((await db.loan_refix_periods.get(uuid))?.annual_rate_bps).toBe(300)
  })

  it('recordExtraPayment books an all-principal loan transaction', async () => {
    const store = useLoansStore()
    const uuid = await store.recordExtraPayment({
      product_uuid: 'm1',
      booked_at: '2026-06-15T00:00:00Z',
      currency: 'EUR',
      amount_cents: 100000,
      principal_cents: 100000,
    })

    const row = await db.transactions.get(uuid)
    expect(row?.loan_payment_type).toBe('extra')
    expect(row?.loan_principal_cents).toBe(100000)
    expect(row?.loan_interest_cents).toBe(0)
    expect(row?.direction).toBe('out')
  })

  it('loadSchedule caches the result and marks it stale on transport failure', async () => {
    const store = useLoansStore()
    vi.mocked(fetchLoanSchedule).mockResolvedValueOnce(sampleSchedule)
    await store.loadSchedule('m1')

    let cached = store.scheduleFor('m1')
    expect(cached?.stale).toBe(false)
    expect(cached?.schedule.summary.monthly_payment_cents).toBe(63265)

    vi.mocked(fetchLoanSchedule).mockRejectedValueOnce(new Error('offline'))
    await store.loadSchedule('m1')

    cached = store.scheduleFor('m1')
    expect(cached?.stale).toBe(true)
    expect(cached?.schedule.summary.monthly_payment_cents).toBe(63265)
  })

  it('loadSchedule stores server errors instead of labeling them offline', async () => {
    const store = useLoansStore()

    vi.mocked(fetchLoanSchedule).mockRejectedValueOnce(
      new ApiRequestError('loan term not found', 404),
    )
    await store.loadSchedule('m1')

    expect(store.scheduleFor('m1')).toBeUndefined()
    expect(store.scheduleErrors.m1).toBe('loan term not found')
  })

  it('loadSchedule falls back to a local schedule when the local term exists', async () => {
    const store = useLoansStore()
    await db.loan_terms.put({
      uuid: 't1',
      product_uuid: 'm1',
      principal_cents: 1420920,
      annual_rate_bps: 89,
      term_months: 72,
      start_date: '2023-05-10',
      amortization: 'annuity',
      payment_day: 10,
      deleted: 0,
      updated_at: '2026-01-01T00:00:00Z',
    })
    await db.loan_refix_periods.put({
      uuid: 'r1',
      product_uuid: 'm1',
      from_date: '2026-05-10',
      to_date: '2029-05-10',
      annual_rate_bps: 309,
      deleted: 0,
      updated_at: '2026-01-01T00:00:00Z',
    })
    vi.mocked(fetchLoanSchedule).mockRejectedValueOnce(
      new ApiRequestError('loan term not found', 404),
    )

    await store.loadSchedule('m1')

    const cached = store.scheduleFor('m1')
    expect(cached?.stale).toBe(true)
    expect(cached?.schedule.summary.original_principal_cents).toBe(1420920)
    expect(cached?.schedule.refix_overview?.[0].from_date).toBe('2023-05-10')
    expect(cached?.schedule.refix_overview?.[1].from_date).toBe('2026-05-10')
    expect(cached?.schedule.refix_overview?.[0].remaining_principal_cents).toBeGreaterThan(0)
    expect(cached?.schedule.refix_overview?.[0].principal_paid_bps).toBeGreaterThan(0)
    expect(store.scheduleErrors.m1).toBeUndefined()
  })
})
