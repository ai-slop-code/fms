import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { liveQuery, type Subscription } from 'dexie'
import { db, type BankRow, type ProductRow } from '@/db/db'
import { fetchBanks } from '@/api/reference'
import { appendOp } from '@/sync/outbox'
import { recordSnapshot } from '@/sync/projectors'
import { triggerAfterWrite } from '@/sync/engine'

export interface ProductInput {
  kind: ProductRow['kind']
  name: string
  bank_code: string
  currency: string
  iban?: string | null
  opening_balance_cents: number
  credit_limit_cents?: number | null
  statement_day?: number | null
  due_day?: number | null
}

/**
 * useProductsStore owns the local products projection and the create/update/
 * delete mutations, each of which appends an op to the outbox and optimistically
 * writes Dexie (05-products-and-ledger §6.2). Rollback on rejection is handled by
 * the product projector via the snapshot it records here.
 */
export const useProductsStore = defineStore('products', () => {
  const products = ref<ProductRow[]>([])
  const banks = ref<BankRow[]>([])
  let sub: Subscription | null = null
  let banksSub: Subscription | null = null

  function start(): void {
    if (sub) return
    sub = liveQuery(() => db.products.where('deleted').equals(0).toArray()).subscribe((rows) => {
      products.value = rows
    })
    banksSub = liveQuery(() => db.banks.toArray()).subscribe((rows) => {
      banks.value = rows
    })
  }

  function stop(): void {
    sub?.unsubscribe()
    banksSub?.unsubscribe()
    sub = null
    banksSub = null
  }

  const currentAccounts = computed(() => products.value.filter((p) => p.kind === 'current'))
  const creditCards = computed(() => products.value.filter((p) => p.kind === 'credit_card'))
  const loans = computed(() => products.value.filter((p) => p.kind === 'loan'))
  const mortgages = computed(() => products.value.filter((p) => p.kind === 'mortgage'))
  const savingsProducts = computed(() => products.value.filter((p) => p.kind === 'savings'))

  function getProduct(uuid: string): ProductRow | undefined {
    return products.value.find((p) => p.uuid === uuid)
  }

  /** loadBanks hydrates the cached bank registry once (online); offline it is a no-op. */
  async function loadBanks(): Promise<void> {
    const count = await db.banks.count()
    if (count > 0) {
      return
    }
    try {
      const fetched = await fetchBanks()
      if (fetched.length > 0) {
        await db.banks.bulkPut(fetched)
      }
    } catch {
      // offline or transient: the cached list (possibly empty) is used.
    }
  }

  async function createProduct(input: ProductInput): Promise<string> {
    const { entity_uuid } = await appendOp({
      entityKind: 'product',
      opType: 'create',
      payload: input,
    })
    const row: ProductRow = {
      uuid: entity_uuid,
      deleted: 0,
      updated_at: new Date().toISOString(),
      ...input,
    }
    await db.products.put(row)
    triggerAfterWrite()
    return entity_uuid
  }

  async function updateProduct(uuid: string, patch: Partial<ProductInput>): Promise<void> {
    const prev = await db.products.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'product',
      opType: 'update',
      entityUUID: uuid,
      payload: patch,
    })
    recordSnapshot(op_id, prev)
    await db.products.update(uuid, { ...patch, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function deleteProduct(uuid: string): Promise<void> {
    const prev = await db.products.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'product',
      opType: 'delete',
      entityUUID: uuid,
      payload: {},
    })
    recordSnapshot(op_id, prev)
    await db.products.update(uuid, { deleted: 1, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  return {
    products,
    banks,
    currentAccounts,
    creditCards,
    loans,
    mortgages,
    savingsProducts,
    start,
    stop,
    getProduct,
    loadBanks,
    createProduct,
    updateProduct,
    deleteProduct,
  }
})
