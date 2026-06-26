import { defineStore } from 'pinia'
import { ref } from 'vue'
import { liveQuery, type Subscription } from 'dexie'
import {
  db,
  type ProductRow,
  type SavingsGoalExpenseRow,
  type SavingsGoalRow,
  type TransactionRow,
} from '@/db/db'
import { computeProductBalance } from '@/composables/useProductBalance'
import { appendOp } from '@/sync/outbox'
import { recordSnapshot } from '@/sync/projectors'
import { triggerAfterWrite } from '@/sync/engine'
import type { ProductInput } from './useProductsStore'

export interface SavingsGoalInput {
  product_uuid: string
  name: string
  buffer_months: number
  target_date?: string | null
  target_horizon_months?: number | null
}

export interface SavingsExpenseInput {
  goal_uuid: string
  label: string
  amount_cents: number
  currency: string
  sort_order: number
  linked_category_uuid?: string | null
  linked_transaction_uuid?: string | null
  linked_recurring_uuid?: string | null
}

export interface SavingsExpenseDraft {
  label: string
  amount_cents: number
}

export type SavingsStatus = 'not_ready' | 'building' | 'funded' | 'overfunded'

export interface SavingsSummary {
  monthlyTotalCents: number
  targetCents: number
  currentSavedCents: number
  remainingCents: number
  overfundedCents: number
  progressPercent: number
  status: SavingsStatus
  suggestedMonthlyContributionCents: number | null
}

export interface SavingsCreateInput {
  product: ProductInput & { kind: 'savings' }
  goal: Omit<SavingsGoalInput, 'product_uuid'>
  expenses: SavingsExpenseDraft[]
}

function monthsUntil(targetDate: string, now = new Date()): number {
  const target = new Date(`${targetDate}T00:00:00Z`)
  if (Number.isNaN(target.getTime())) {
    return 1
  }
  const months =
    (target.getUTCFullYear() - now.getUTCFullYear()) * 12 + target.getUTCMonth() - now.getUTCMonth()
  return Math.max(months, 1)
}

export function deriveSavingsSummary(
  product: ProductRow | undefined,
  goal: SavingsGoalRow | undefined,
  expenses: SavingsGoalExpenseRow[],
  transactions: TransactionRow[],
  now = new Date(),
): SavingsSummary {
  const activeExpenses = expenses.filter((e) => e.deleted === 0)
  const monthlyTotalCents = activeExpenses.reduce((sum, e) => sum + e.amount_cents, 0)
  const targetCents = goal ? monthlyTotalCents * goal.buffer_months : 0
  const currentSavedCents = product ? computeProductBalance(product, transactions).postedCents : 0
  const remainingCents = Math.max(targetCents - currentSavedCents, 0)
  const overfundedCents = Math.max(currentSavedCents - targetCents, 0)
  const progressPercent =
    targetCents === 0 ? 0 : Math.min(Math.max((currentSavedCents / targetCents) * 100, 0), 100)
  const status: SavingsStatus =
    targetCents === 0 || activeExpenses.length === 0
      ? 'not_ready'
      : currentSavedCents < targetCents
        ? 'building'
        : currentSavedCents === targetCents
          ? 'funded'
          : 'overfunded'
  let suggestedMonthlyContributionCents: number | null = null
  if (goal && remainingCents > 0) {
    const months = goal.target_date
      ? monthsUntil(goal.target_date, now)
      : (goal.target_horizon_months ?? 0)
    if (months > 0) {
      suggestedMonthlyContributionCents = Math.ceil(remainingCents / months)
    }
  }
  return {
    monthlyTotalCents,
    targetCents,
    currentSavedCents,
    remainingCents,
    overfundedCents,
    progressPercent,
    status,
    suggestedMonthlyContributionCents,
  }
}

export const useSavingsStore = defineStore('savings', () => {
  const goals = ref<SavingsGoalRow[]>([])
  const expenses = ref<SavingsGoalExpenseRow[]>([])
  const transactions = ref<TransactionRow[]>([])
  let goalsSub: Subscription | null = null
  let expensesSub: Subscription | null = null
  let txSub: Subscription | null = null

  function start(): void {
    if (goalsSub) return
    goalsSub = liveQuery(() => db.savings_goals.where('deleted').equals(0).toArray()).subscribe(
      (rows) => {
        goals.value = rows
      },
    )
    expensesSub = liveQuery(() =>
      db.savings_goal_expenses.where('deleted').equals(0).toArray(),
    ).subscribe((rows) => {
      expenses.value = rows
    })
    txSub = liveQuery(() => db.transactions.where('deleted').equals(0).toArray()).subscribe(
      (rows) => {
        transactions.value = rows
      },
    )
  }

  function stop(): void {
    goalsSub?.unsubscribe()
    expensesSub?.unsubscribe()
    txSub?.unsubscribe()
    goalsSub = null
    expensesSub = null
    txSub = null
  }

  function goalForProduct(productUuid: string): SavingsGoalRow | undefined {
    return goals.value.find((g) => g.product_uuid === productUuid)
  }

  function expensesForGoal(goalUuid: string): SavingsGoalExpenseRow[] {
    return expenses.value
      .filter((e) => e.goal_uuid === goalUuid)
      .sort((a, b) => a.sort_order - b.sort_order || a.label.localeCompare(b.label))
  }

  function transactionsForProduct(productUuid: string): TransactionRow[] {
    return transactions.value.filter((t) => t.product_uuid === productUuid)
  }

  function summaryForProduct(product: ProductRow | undefined): SavingsSummary {
    const goal = product ? goalForProduct(product.uuid) : undefined
    return deriveSavingsSummary(
      product,
      goal,
      goal ? expensesForGoal(goal.uuid) : [],
      product ? transactionsForProduct(product.uuid) : [],
    )
  }

  async function createSavingsProductWithGoal(input: SavingsCreateInput): Promise<string> {
    const productOp = await appendOp({
      entityKind: 'product',
      opType: 'create',
      payload: input.product,
    })
    const productUuid = productOp.entity_uuid
    const goalInput: SavingsGoalInput = { ...input.goal, product_uuid: productUuid }
    const goalOp = await appendOp({
      entityKind: 'savings_goal',
      opType: 'create',
      payload: goalInput,
    })
    const now = new Date().toISOString()
    await db.products.put({
      uuid: productUuid,
      deleted: 0,
      updated_at: now,
      ...input.product,
    })
    await db.savings_goals.put({
      uuid: goalOp.entity_uuid,
      deleted: 0,
      updated_at: now,
      ...goalInput,
    })
    for (const [index, draft] of input.expenses.entries()) {
      const expenseInput: SavingsExpenseInput = {
        goal_uuid: goalOp.entity_uuid,
        label: draft.label,
        amount_cents: draft.amount_cents,
        currency: input.product.currency,
        sort_order: index,
      }
      const expenseOp = await appendOp({
        entityKind: 'savings_goal_expense',
        opType: 'create',
        payload: expenseInput,
      })
      await db.savings_goal_expenses.put({
        uuid: expenseOp.entity_uuid,
        deleted: 0,
        updated_at: now,
        ...expenseInput,
      })
    }
    triggerAfterWrite()
    return productUuid
  }

  async function updateGoal(uuid: string, patch: Partial<SavingsGoalInput>): Promise<void> {
    const prev = await db.savings_goals.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'savings_goal',
      opType: 'update',
      entityUUID: uuid,
      payload: patch,
    })
    recordSnapshot(op_id, prev)
    await db.savings_goals.update(uuid, { ...patch, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function deleteGoal(uuid: string): Promise<void> {
    const prev = await db.savings_goals.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'savings_goal',
      opType: 'delete',
      entityUUID: uuid,
      payload: {},
    })
    recordSnapshot(op_id, prev)
    await db.savings_goals.update(uuid, { deleted: 1, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function addExpenseLine(input: SavingsExpenseInput): Promise<string> {
    const { entity_uuid } = await appendOp({
      entityKind: 'savings_goal_expense',
      opType: 'create',
      payload: input,
    })
    await db.savings_goal_expenses.put({
      uuid: entity_uuid,
      deleted: 0,
      updated_at: new Date().toISOString(),
      ...input,
    })
    triggerAfterWrite()
    return entity_uuid
  }

  async function updateExpenseLine(
    uuid: string,
    patch: Partial<SavingsExpenseInput>,
  ): Promise<void> {
    const prev = await db.savings_goal_expenses.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'savings_goal_expense',
      opType: 'update',
      entityUUID: uuid,
      payload: patch,
    })
    recordSnapshot(op_id, prev)
    await db.savings_goal_expenses.update(uuid, { ...patch, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function deleteExpenseLine(uuid: string): Promise<void> {
    const prev = await db.savings_goal_expenses.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'savings_goal_expense',
      opType: 'delete',
      entityUUID: uuid,
      payload: {},
    })
    recordSnapshot(op_id, prev)
    await db.savings_goal_expenses.update(uuid, {
      deleted: 1,
      updated_at: new Date().toISOString(),
    })
    triggerAfterWrite()
  }

  async function reorderExpenseLines(goalUuid: string, uuids: string[]): Promise<void> {
    for (const [index, uuid] of uuids.entries()) {
      await updateExpenseLine(uuid, { goal_uuid: goalUuid, sort_order: index })
    }
  }

  return {
    goals,
    expenses,
    transactions,
    start,
    stop,
    goalForProduct,
    expensesForGoal,
    transactionsForProduct,
    summaryForProduct,
    createSavingsProductWithGoal,
    updateGoal,
    deleteGoal,
    addExpenseLine,
    updateExpenseLine,
    deleteExpenseLine,
    reorderExpenseLines,
  }
})
