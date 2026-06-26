import type { Op } from '@/api/sync'
import {
  db,
  type ProductRow,
  type TransactionRow,
  type LoanTermRow,
  type RefixPeriodRow,
  type SavingsGoalRow,
  type SavingsGoalExpenseRow,
} from '@/db/db'
import { registerProjector } from './registry'

type Table =
  | 'products'
  | 'transactions'
  | 'loan_terms'
  | 'loan_refix_periods'
  | 'savings_goals'
  | 'savings_goal_expenses'

// Snapshots of pre-write projection rows keyed by op_id, captured when a store
// applies an optimistic update/delete so a server rejection can be rolled back
// to the exact prior state. Creates need no snapshot (rollback deletes the row).
const snapshots = new Map<
  string,
  | ProductRow
  | TransactionRow
  | LoanTermRow
  | RefixPeriodRow
  | SavingsGoalRow
  | SavingsGoalExpenseRow
  | undefined
>()

/** recordSnapshot stores the prior row (or undefined) for a pending op_id. */
export function recordSnapshot(
  opId: string,
  row:
    | ProductRow
    | TransactionRow
    | LoanTermRow
    | RefixPeriodRow
    | SavingsGoalRow
    | SavingsGoalExpenseRow
    | undefined,
): void {
  snapshots.set(opId, row)
}

function payloadOf(op: Op): Record<string, unknown> {
  return (op.payload as Record<string, unknown>) ?? {}
}

async function applyProductRemote(op: Op): Promise<void> {
  if (op.op_type === 'delete') {
    await db.products.update(op.entity_uuid, {
      deleted: 1,
      updated_at: op.created_at ?? new Date().toISOString(),
    })
    return
  }
  const existing = await db.products.get(op.entity_uuid)
  const base: ProductRow = {
    uuid: op.entity_uuid,
    kind: 'current',
    name: '',
    bank_code: '',
    currency: '',
    opening_balance_cents: 0,
    deleted: 0,
    updated_at: op.created_at ?? new Date().toISOString(),
  }
  const merged: ProductRow = {
    ...base,
    ...(existing ?? {}),
    ...(payloadOf(op) as Partial<ProductRow>),
  }
  merged.uuid = op.entity_uuid
  await db.products.put(merged)
}

async function applyTransactionRemote(op: Op): Promise<void> {
  if (op.op_type === 'delete') {
    await db.transactions.update(op.entity_uuid, {
      deleted: 1,
      updated_at: op.created_at ?? new Date().toISOString(),
    })
    return
  }
  const existing = await db.transactions.get(op.entity_uuid)
  const base: TransactionRow = {
    uuid: op.entity_uuid,
    product_uuid: '',
    booked_at: '',
    direction: 'out',
    amount_cents: 0,
    currency: '',
    status: 'posted',
    fee_cents: 0,
    source: 'manual',
    deleted: 0,
    updated_at: op.created_at ?? new Date().toISOString(),
  }
  const merged: TransactionRow = {
    ...base,
    ...(existing ?? {}),
    ...(payloadOf(op) as Partial<TransactionRow>),
  }
  merged.uuid = op.entity_uuid
  await db.transactions.put(merged)
}

async function applyLoanTermRemote(op: Op): Promise<void> {
  if (op.op_type === 'delete') {
    await db.loan_terms.update(op.entity_uuid, {
      deleted: 1,
      updated_at: op.created_at ?? new Date().toISOString(),
    })
    return
  }
  const existing = await db.loan_terms.get(op.entity_uuid)
  const base: LoanTermRow = {
    uuid: op.entity_uuid,
    product_uuid: '',
    principal_cents: 0,
    term_months: 0,
    start_date: '',
    amortization: 'annuity',
    deleted: 0,
    updated_at: op.created_at ?? new Date().toISOString(),
  }
  const merged: LoanTermRow = {
    ...base,
    ...(existing ?? {}),
    ...(payloadOf(op) as Partial<LoanTermRow>),
  }
  merged.uuid = op.entity_uuid
  await db.loan_terms.put(merged)
}

async function applyLoanRefixRemote(op: Op): Promise<void> {
  if (op.op_type === 'delete') {
    await db.loan_refix_periods.update(op.entity_uuid, {
      deleted: 1,
      updated_at: op.created_at ?? new Date().toISOString(),
    })
    return
  }
  const existing = await db.loan_refix_periods.get(op.entity_uuid)
  const base: RefixPeriodRow = {
    uuid: op.entity_uuid,
    product_uuid: '',
    from_date: '',
    to_date: '',
    annual_rate_bps: 0,
    deleted: 0,
    updated_at: op.created_at ?? new Date().toISOString(),
  }
  const merged: RefixPeriodRow = {
    ...base,
    ...(existing ?? {}),
    ...(payloadOf(op) as Partial<RefixPeriodRow>),
  }
  merged.uuid = op.entity_uuid
  await db.loan_refix_periods.put(merged)
}

async function applySavingsGoalRemote(op: Op): Promise<void> {
  if (op.op_type === 'delete') {
    await db.savings_goals.update(op.entity_uuid, {
      deleted: 1,
      updated_at: op.created_at ?? new Date().toISOString(),
    })
    return
  }
  const existing = await db.savings_goals.get(op.entity_uuid)
  const base: SavingsGoalRow = {
    uuid: op.entity_uuid,
    product_uuid: '',
    name: '',
    buffer_months: 1,
    deleted: 0,
    updated_at: op.created_at ?? new Date().toISOString(),
  }
  const merged: SavingsGoalRow = {
    ...base,
    ...(existing ?? {}),
    ...(payloadOf(op) as Partial<SavingsGoalRow>),
  }
  merged.uuid = op.entity_uuid
  await db.savings_goals.put(merged)
}

async function applySavingsExpenseRemote(op: Op): Promise<void> {
  if (op.op_type === 'delete') {
    await db.savings_goal_expenses.update(op.entity_uuid, {
      deleted: 1,
      updated_at: op.created_at ?? new Date().toISOString(),
    })
    return
  }
  const existing = await db.savings_goal_expenses.get(op.entity_uuid)
  const base: SavingsGoalExpenseRow = {
    uuid: op.entity_uuid,
    goal_uuid: '',
    label: '',
    amount_cents: 0,
    currency: '',
    sort_order: 0,
    deleted: 0,
    updated_at: op.created_at ?? new Date().toISOString(),
  }
  const merged: SavingsGoalExpenseRow = {
    ...base,
    ...(existing ?? {}),
    ...(payloadOf(op) as Partial<SavingsGoalExpenseRow>),
  }
  merged.uuid = op.entity_uuid
  await db.savings_goal_expenses.put(merged)
}

async function rollback(table: Table, op: Op): Promise<void> {
  if (op.op_type === 'create') {
    await db.table(table).delete(op.entity_uuid)
  } else if (snapshots.has(op.op_id)) {
    const prev = snapshots.get(op.op_id)
    if (prev) {
      await db.table(table).put(prev)
    } else {
      await db.table(table).delete(op.entity_uuid)
    }
  }
  snapshots.delete(op.op_id)
}

/**
 * registerDomainProjectors wires the product and transaction projectors into
 * the sync registry so pulled ops hydrate Dexie and rejected optimistic writes
 * roll back (05-products-and-ledger §6.2). Idempotent — re-registering simply
 * overwrites the existing entries.
 */
export function registerDomainProjectors(): void {
  registerProjector({
    kind: 'product',
    applyRemote: applyProductRemote,
    rollback: (op) => rollback('products', op),
  })
  registerProjector({
    kind: 'transaction',
    applyRemote: applyTransactionRemote,
    rollback: (op) => rollback('transactions', op),
  })
  registerProjector({
    kind: 'loan_term',
    applyRemote: applyLoanTermRemote,
    rollback: (op) => rollback('loan_terms', op),
  })
  registerProjector({
    kind: 'loan_refix',
    applyRemote: applyLoanRefixRemote,
    rollback: (op) => rollback('loan_refix_periods', op),
  })
  registerProjector({
    kind: 'savings_goal',
    applyRemote: applySavingsGoalRemote,
    rollback: (op) => rollback('savings_goals', op),
  })
  registerProjector({
    kind: 'savings_goal_expense',
    applyRemote: applySavingsExpenseRemote,
    rollback: (op) => rollback('savings_goal_expenses', op),
  })
}
