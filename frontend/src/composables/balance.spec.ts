import { describe, expect, it } from 'vitest'
import type { ProductRow, TransactionRow } from '@/db/db'
import { computeProductBalance } from './useProductBalance'
import { computeCreditCardSummary } from './useCreditCardSummary'

function product(overrides: Partial<ProductRow> = {}): ProductRow {
  return {
    uuid: 'p1',
    kind: 'current',
    name: 'Main',
    bank_code: 'slsp',
    currency: 'EUR',
    opening_balance_cents: 0,
    deleted: 0,
    updated_at: '2024-01-01T00:00:00Z',
    ...overrides,
  }
}

function tx(overrides: Partial<TransactionRow> = {}): TransactionRow {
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

describe('computeProductBalance', () => {
  it('adds posted in, subtracts posted out and fees', () => {
    const p = product({ opening_balance_cents: 1000 })
    const txs = [
      tx({ direction: 'in', amount_cents: 500 }),
      tx({ direction: 'out', amount_cents: 200, fee_cents: 30 }),
    ]
    const { postedCents, pendingCents } = computeProductBalance(p, txs)
    expect(postedCents).toBe(1000 + 500 - 200 - 30)
    expect(pendingCents).toBe(0)
  })

  it('keeps pending separate and excludes reverted and deleted', () => {
    const p = product({ opening_balance_cents: 0 })
    const txs = [
      tx({ direction: 'in', amount_cents: 100, status: 'pending' }),
      tx({ direction: 'out', amount_cents: 50, status: 'reverted' }),
      tx({ direction: 'out', amount_cents: 70, deleted: 1 }),
      tx({ direction: 'in', amount_cents: 40, status: 'posted' }),
    ]
    const { postedCents, pendingCents } = computeProductBalance(p, txs)
    expect(postedCents).toBe(40)
    expect(pendingCents).toBe(100)
  })
})

describe('computeCreditCardSummary', () => {
  it('computes outstanding and available credit', () => {
    const p = product({
      kind: 'credit_card',
      credit_limit_cents: 100_000,
      statement_day: 15,
      due_day: 1,
      opening_balance_cents: 0,
    })
    const txs = [tx({ direction: 'out', amount_cents: 30_000, booked_at: '2024-06-10T00:00:00Z' })]
    const summary = computeCreditCardSummary(p, txs, new Date('2024-06-20T00:00:00Z'))
    expect(summary.outstandingCents).toBe(-30_000)
    expect(summary.availableCreditCents).toBe(70_000)
  })

  it('rolls the next statement and due dates to next month and clamps to 28', () => {
    const p = product({ kind: 'credit_card', credit_limit_cents: 0, statement_day: 31, due_day: 5 })
    const summary = computeCreditCardSummary(p, [], new Date('2024-06-20T00:00:00Z'))
    // statement_day 31 clamps to 28; 28 June is after the 20th → same month
    expect(summary.nextStatementDate).toBe('2024-06-28')
    // due_day 5 already passed in June → rolls to July
    expect(summary.nextDueDate).toBe('2024-07-05')
  })

  it('sums the statement balance since the last statement day', () => {
    const p = product({ kind: 'credit_card', credit_limit_cents: 0, statement_day: 15, due_day: 1 })
    const txs = [
      tx({ direction: 'out', amount_cents: 100, booked_at: '2024-06-10T00:00:00Z' }), // before last stmt (15th)
      tx({ direction: 'out', amount_cents: 200, booked_at: '2024-06-18T00:00:00Z' }), // after
    ]
    const summary = computeCreditCardSummary(p, txs, new Date('2024-06-20T00:00:00Z'))
    expect(summary.statementBalanceCents).toBe(-200)
  })
})
