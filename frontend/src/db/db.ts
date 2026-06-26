import Dexie, { type Table } from 'dexie'
import type { OpType } from '@/api/sync'

/** Outbox row state machine (03-sync-substrate §7). */
export type OutboxState = 'pending' | 'inflight' | 'acked' | 'rejected'

export interface OutboxRow {
  localId?: number
  op_id: string
  entity_kind: string
  entity_uuid: string
  op_type: OpType
  hlc: string
  payload: unknown
  state: OutboxState
  seq?: number
  created_at: string
}

/** Generic key/value row for cursors, device_uuid and HLC state. */
export interface MetaRow {
  key: string
  value: unknown
}

export type ProductKind = 'current' | 'credit_card' | 'loan' | 'mortgage' | 'savings'

/** Local projection of a `product` entity (05-products-and-ledger §3.2). */
export interface ProductRow {
  uuid: string
  kind: ProductKind
  name: string
  bank_code: string
  currency: string
  iban?: string | null
  opening_balance_cents: number
  credit_limit_cents?: number | null
  statement_day?: number | null
  due_day?: number | null
  deleted: number // 0 | 1 (indexed)
  updated_at: string
}

export type TxDirection = 'in' | 'out'
export type TxStatus = 'posted' | 'pending' | 'reverted'

/** Local projection of a `transaction` entity (05-products-and-ledger §3.3). */
export interface TransactionRow {
  uuid: string
  product_uuid: string
  booked_at: string
  value_date?: string | null
  direction: TxDirection
  amount_cents: number
  currency: string
  status: TxStatus
  counterparty?: string | null
  counterparty_iban?: string | null
  description?: string | null
  fee_cents: number
  balance_cents?: number | null
  bank_category?: string | null
  bank_tx_type?: string | null
  category_uuid?: string | null
  transfer_group_uuid?: string | null
  external_ref?: string | null
  dedup_hash?: string | null
  source: 'manual' | 'import'
  // Loan payment split (06-loans-and-mortgages §5.3); only set on loan/mortgage
  // products.
  loan_principal_cents?: number | null
  loan_interest_cents?: number | null
  loan_payment_type?: LoanPaymentType | null
  deleted: number // 0 | 1 (indexed)
  updated_at: string
}

export type LoanMethod = 'annuity' | 'linear'
export type LoanPaymentType = 'scheduled' | 'extra'

/** Local projection of a `loan_term` entity (06-loans-and-mortgages §3.2). */
export interface LoanTermRow {
  uuid: string
  product_uuid: string
  principal_cents: number
  annual_rate_bps?: number | null
  term_months: number
  start_date: string
  amortization: LoanMethod
  payment_day?: number | null
  property_uuid?: string | null
  deleted: number // 0 | 1 (indexed)
  updated_at: string
}

/** Local projection of a `loan_refix` entity (06-loans-and-mortgages §3.3). */
export interface RefixPeriodRow {
  uuid: string
  product_uuid: string
  from_date: string
  to_date: string
  annual_rate_bps: number
  deleted: number // 0 | 1 (indexed)
  updated_at: string
}

/** Local projection of a `savings_goal` entity (09-savings §3.1). */
export interface SavingsGoalRow {
  uuid: string
  product_uuid: string
  name: string
  buffer_months: number
  target_date?: string | null
  target_horizon_months?: number | null
  deleted: number // 0 | 1 (indexed)
  updated_at: string
}

/** Local projection of a `savings_goal_expense` entity (09-savings §3.2). */
export interface SavingsGoalExpenseRow {
  uuid: string
  goal_uuid: string
  label: string
  amount_cents: number
  currency: string
  sort_order: number
  linked_category_uuid?: string | null
  linked_transaction_uuid?: string | null
  linked_recurring_uuid?: string | null
  deleted: number // 0 | 1 (indexed)
  updated_at: string
}

/** Cached bank registry row (reference data, §6.4). */
export interface BankRow {
  code: string
  name: string
  country: string
}

export class FmsDatabase extends Dexie {
  outbox!: Table<OutboxRow, number>
  meta!: Table<MetaRow, string>
  products!: Table<ProductRow, string>
  transactions!: Table<TransactionRow, string>
  loan_terms!: Table<LoanTermRow, string>
  loan_refix_periods!: Table<RefixPeriodRow, string>
  savings_goals!: Table<SavingsGoalRow, string>
  savings_goal_expenses!: Table<SavingsGoalExpenseRow, string>
  banks!: Table<BankRow, string>

  constructor() {
    super('fms')
    // v1 establishes the sync substrate tables (03-sync-substrate §7); feature
    // specs bump the version to add their projection tables.
    this.version(1).stores({
      outbox: '++localId, op_id, entity_kind, entity_uuid, state',
      meta: 'key',
    })
    // v2 adds the products & ledger projection tables (05-products-and-ledger §6.1).
    this.version(2).stores({
      outbox: '++localId, op_id, entity_kind, entity_uuid, state',
      meta: 'key',
      products: 'uuid, kind, bank_code, deleted',
      transactions: 'uuid, product_uuid, booked_at, status, deleted, [product_uuid+booked_at]',
      banks: 'code',
    })
    // v3 adds the loan & mortgage projection tables (06-loans-and-mortgages §6.1).
    this.version(3).stores({
      outbox: '++localId, op_id, entity_kind, entity_uuid, state',
      meta: 'key',
      products: 'uuid, kind, bank_code, deleted',
      transactions: 'uuid, product_uuid, booked_at, status, deleted, [product_uuid+booked_at]',
      loan_terms: 'uuid, product_uuid, deleted',
      loan_refix_periods: 'uuid, product_uuid, from_date, deleted',
      banks: 'code',
    })
    // v4 keeps the same indexes but backfills imported transaction metadata.
    this.version(4)
      .stores({
        outbox: '++localId, op_id, entity_kind, entity_uuid, state',
        meta: 'key',
        products: 'uuid, kind, bank_code, deleted',
        transactions: 'uuid, product_uuid, booked_at, status, deleted, [product_uuid+booked_at]',
        loan_terms: 'uuid, product_uuid, deleted',
        loan_refix_periods: 'uuid, product_uuid, from_date, deleted',
        banks: 'code',
      })
      .upgrade(async (tx) => {
        await tx
          .table('transactions')
          .toCollection()
          .modify((row: TransactionRow & { source?: TransactionRow['source'] }) => {
            if (!row.source) {
              row.source = 'manual'
            }
          })
      })
    // v5 adds savings goal projection tables (09-savings §6.1).
    this.version(5).stores({
      outbox: '++localId, op_id, entity_kind, entity_uuid, state',
      meta: 'key',
      products: 'uuid, kind, bank_code, deleted',
      transactions: 'uuid, product_uuid, booked_at, status, deleted, [product_uuid+booked_at]',
      loan_terms: 'uuid, product_uuid, deleted',
      loan_refix_periods: 'uuid, product_uuid, from_date, deleted',
      savings_goals: 'uuid, product_uuid, deleted',
      savings_goal_expenses: 'uuid, goal_uuid, sort_order, deleted',
      banks: 'code',
    })
  }
}

export const db = new FmsDatabase()
