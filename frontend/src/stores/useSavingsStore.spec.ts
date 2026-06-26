import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/sync/engine', () => ({ triggerAfterWrite: vi.fn() }))

import { db, type ProductRow, type SavingsGoalExpenseRow, type SavingsGoalRow } from '@/db/db'
import { registerDomainProjectors } from '@/sync/projectors'
import { clearProjectors, getProjector } from '@/sync/registry'
import { deriveSavingsSummary, useSavingsStore } from './useSavingsStore'

describe('useSavingsStore', () => {
  beforeEach(async () => {
    setActivePinia(createPinia())
    await db.outbox.clear()
    await db.meta.clear()
    await db.products.clear()
    await db.transactions.clear()
    await db.savings_goals.clear()
    await db.savings_goal_expenses.clear()
    clearProjectors()
    registerDomainProjectors()
    vi.clearAllMocks()
  })

  it('creates a savings product, goal and initial expense lines optimistically', async () => {
    const store = useSavingsStore()
    const productUuid = await store.createSavingsProductWithGoal({
      product: {
        kind: 'savings',
        name: 'Flat buffer',
        bank_code: 'slsp',
        currency: 'EUR',
        iban: null,
        opening_balance_cents: 50000,
      },
      goal: {
        name: 'Flat buffer',
        buffer_months: 6,
        target_date: null,
        target_horizon_months: 12,
      },
      expenses: [
        { label: 'Mortgage', amount_cents: 100000 },
        { label: 'Utilities', amount_cents: 25000 },
      ],
    })

    expect((await db.products.get(productUuid))?.kind).toBe('savings')
    const goal = await db.savings_goals.where('product_uuid').equals(productUuid).first()
    expect(goal?.buffer_months).toBe(6)
    expect(await db.savings_goal_expenses.count()).toBe(2)

    const ops = await db.outbox.toArray()
    expect(ops.map((op) => op.entity_kind)).toEqual([
      'product',
      'savings_goal',
      'savings_goal_expense',
      'savings_goal_expense',
    ])
  })

  it('rolls back a rejected optimistic expense create', async () => {
    const store = useSavingsStore()
    const uuid = await store.addExpenseLine({
      goal_uuid: 'goal1',
      label: 'Insurance',
      amount_cents: 40000,
      currency: 'EUR',
      sort_order: 0,
    })
    expect(await db.savings_goal_expenses.get(uuid)).toBeDefined()

    const op = (await db.outbox.toArray())[0]
    const projector = getProjector('savings_goal_expense')!
    await projector.rollback({
      op_id: op.op_id,
      entity_uuid: uuid,
      op_type: 'create',
      entity_kind: 'savings_goal_expense',
      device_uuid: 'd',
      hlc: op.hlc,
      payload: {},
    })

    expect(await db.savings_goal_expenses.get(uuid)).toBeUndefined()
  })

  it('derives target, progress, status and monthly contribution', () => {
    const product: ProductRow = {
      uuid: 'p1',
      kind: 'savings',
      name: 'Buffer',
      bank_code: 'slsp',
      currency: 'EUR',
      opening_balance_cents: 100000,
      deleted: 0,
      updated_at: '2026-01-01T00:00:00Z',
    }
    const goal: SavingsGoalRow = {
      uuid: 'g1',
      product_uuid: 'p1',
      name: 'Buffer',
      buffer_months: 6,
      target_horizon_months: 10,
      deleted: 0,
      updated_at: '2026-01-01T00:00:00Z',
    }
    const expenses: SavingsGoalExpenseRow[] = [
      {
        uuid: 'e1',
        goal_uuid: 'g1',
        label: 'Mortgage',
        amount_cents: 100000,
        currency: 'EUR',
        sort_order: 0,
        deleted: 0,
        updated_at: '2026-01-01T00:00:00Z',
      },
      {
        uuid: 'e2',
        goal_uuid: 'g1',
        label: 'Utilities',
        amount_cents: 50000,
        currency: 'EUR',
        sort_order: 1,
        deleted: 0,
        updated_at: '2026-01-01T00:00:00Z',
      },
    ]

    const summary = deriveSavingsSummary(
      product,
      goal,
      expenses,
      [],
      new Date('2026-01-01T00:00:00Z'),
    )

    expect(summary.monthlyTotalCents).toBe(150000)
    expect(summary.targetCents).toBe(900000)
    expect(summary.currentSavedCents).toBe(100000)
    expect(summary.remainingCents).toBe(800000)
    expect(summary.progressPercent).toBeCloseTo(11.11, 1)
    expect(summary.status).toBe('building')
    expect(summary.suggestedMonthlyContributionCents).toBe(80000)
  })
})
