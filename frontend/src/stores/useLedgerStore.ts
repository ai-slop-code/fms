import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { liveQuery, type Subscription } from 'dexie'
import { db, type TransactionRow, type TxDirection, type TxStatus } from '@/db/db'
import { appendOp } from '@/sync/outbox'
import { recordSnapshot } from '@/sync/projectors'
import { triggerAfterWrite } from '@/sync/engine'

export interface TransactionInput {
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
}

export interface LedgerFilters {
  from: string
  to: string
  direction: '' | TxDirection
  status: '' | TxStatus
  search: string
}

/**
 * useLedgerStore owns a single product's transaction ledger projection plus the
 * add/edit/delete mutations (05-products-and-ledger §6.2). Reads are filtered
 * and ordered newest-first; mutations append ops and optimistically write Dexie.
 */
export const useLedgerStore = defineStore('ledger', () => {
  const productUuid = ref<string>('')
  const transactions = ref<TransactionRow[]>([])
  const filters = ref<LedgerFilters>({ from: '', to: '', direction: '', status: '', search: '' })
  let sub: Subscription | null = null

  function setProduct(uuid: string): void {
    if (uuid === productUuid.value && sub) return
    productUuid.value = uuid
    sub?.unsubscribe()
    sub = liveQuery(() =>
      db.transactions
        .where('[product_uuid+booked_at]')
        .between([uuid, ''], [uuid, '\uffff'])
        .toArray(),
    ).subscribe((rows) => {
      transactions.value = rows.filter((t) => t.deleted === 0)
    })
  }

  function stop(): void {
    sub?.unsubscribe()
    sub = null
  }

  const filtered = computed(() => {
    const f = filters.value
    const needle = f.search.trim().toLowerCase()
    return transactions.value
      .filter((t) => {
        if (f.direction && t.direction !== f.direction) return false
        if (f.status && t.status !== f.status) return false
        if (f.from && t.booked_at < f.from) return false
        if (f.to && t.booked_at > f.to + '\uffff') return false
        if (needle) {
          const hay = `${t.counterparty ?? ''} ${t.description ?? ''}`.toLowerCase()
          if (!hay.includes(needle)) return false
        }
        return true
      })
      .sort((a, b) => (a.booked_at < b.booked_at ? 1 : a.booked_at > b.booked_at ? -1 : 0))
  })

  async function addTransaction(input: TransactionInput): Promise<string> {
    const { entity_uuid } = await appendOp({
      entityKind: 'transaction',
      opType: 'create',
      payload: input,
    })
    const row: TransactionRow = {
      uuid: entity_uuid,
      deleted: 0,
      updated_at: new Date().toISOString(),
      source: 'manual',
      ...input,
    }
    await db.transactions.put(row)
    triggerAfterWrite()
    return entity_uuid
  }

  async function editTransaction(uuid: string, patch: Partial<TransactionInput>): Promise<void> {
    const prev = await db.transactions.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'transaction',
      opType: 'update',
      entityUUID: uuid,
      payload: patch,
    })
    recordSnapshot(op_id, prev)
    await db.transactions.update(uuid, { ...patch, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function deleteTransaction(uuid: string): Promise<void> {
    const prev = await db.transactions.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'transaction',
      opType: 'delete',
      entityUUID: uuid,
      payload: {},
    })
    recordSnapshot(op_id, prev)
    await db.transactions.update(uuid, { deleted: 1, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  return {
    productUuid,
    transactions,
    filters,
    filtered,
    setProduct,
    stop,
    addTransaction,
    editTransaction,
    deleteTransaction,
  }
})
