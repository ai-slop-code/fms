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

export type ProductKind = 'current' | 'credit_card'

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
  direction: TxDirection
  amount_cents: number
  currency: string
  status: TxStatus
  counterparty?: string | null
  counterparty_iban?: string | null
  description?: string | null
  fee_cents: number
  balance_cents?: number | null
  category_uuid?: string | null
  transfer_group_uuid?: string | null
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
  }
}

export const db = new FmsDatabase()
