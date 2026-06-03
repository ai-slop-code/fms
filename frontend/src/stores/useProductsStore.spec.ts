import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/sync/engine', () => ({ triggerAfterWrite: vi.fn() }))

import { db } from '@/db/db'
import { registerDomainProjectors } from '@/sync/projectors'
import { clearProjectors, getProjector } from '@/sync/registry'
import { useProductsStore, type ProductInput } from './useProductsStore'

const baseInput: ProductInput = {
  kind: 'current',
  name: 'Main',
  bank_code: 'slsp',
  currency: 'EUR',
  opening_balance_cents: 1000,
}

describe('useProductsStore', () => {
  beforeEach(async () => {
    setActivePinia(createPinia())
    await db.outbox.clear()
    await db.meta.clear()
    await db.products.clear()
    clearProjectors()
    registerDomainProjectors()
    vi.clearAllMocks()
  })

  it('createProduct appends an op and writes an optimistic row', async () => {
    const store = useProductsStore()
    const uuid = await store.createProduct(baseInput)

    const row = await db.products.get(uuid)
    expect(row?.name).toBe('Main')
    expect(row?.deleted).toBe(0)

    const ops = await db.outbox.toArray()
    expect(ops).toHaveLength(1)
    expect(ops[0].entity_kind).toBe('product')
    expect(ops[0].op_type).toBe('create')
    expect(ops[0].entity_uuid).toBe(uuid)
  })

  it('rolls back the optimistic create when the op is rejected', async () => {
    const store = useProductsStore()
    const uuid = await store.createProduct(baseInput)
    const op = (await db.outbox.toArray())[0]

    const projector = getProjector('product')
    expect(projector).toBeDefined()
    await projector!.rollback({
      op_id: op.op_id,
      entity_uuid: uuid,
      op_type: 'create',
      entity_kind: 'product',
      device_uuid: 'd',
      hlc: op.hlc,
      payload: {},
    })

    expect(await db.products.get(uuid)).toBeUndefined()
  })

  it('deleteProduct tombstones the row and rolls back to the prior state', async () => {
    const store = useProductsStore()
    const uuid = await store.createProduct(baseInput)
    await store.deleteProduct(uuid)

    expect((await db.products.get(uuid))?.deleted).toBe(1)

    const deleteOp = (await db.outbox.toArray()).find((o) => o.op_type === 'delete')!
    const projector = getProjector('product')!
    await projector.rollback({
      op_id: deleteOp.op_id,
      entity_uuid: uuid,
      op_type: 'delete',
      entity_kind: 'product',
      device_uuid: 'd',
      hlc: deleteOp.hlc,
      payload: {},
    })

    expect((await db.products.get(uuid))?.deleted).toBe(0)
  })
})
