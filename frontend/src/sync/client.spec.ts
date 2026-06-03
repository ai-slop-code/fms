import { beforeEach, describe, expect, it, vi } from 'vitest'

const errorToast = vi.fn()
vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: errorToast, info: vi.fn(), success: vi.fn(), dismiss: vi.fn() }),
}))

vi.mock('@/api/sync', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/sync')>()
  return { ...actual, pushOps: vi.fn(), pullOps: vi.fn() }
})

import { pullOps, pushOps, type Op } from '@/api/sync'
import { db } from '@/db/db'
import { metaRepo } from '@/db/meta'
import { appendOp } from './outbox'
import { clearProjectors, registerProjector } from './registry'
import { pull, push } from './client'

describe('sync/client', () => {
  beforeEach(async () => {
    await db.outbox.clear()
    await db.meta.clear()
    clearProjectors()
    vi.clearAllMocks()
  })

  it('marks accepted ops as acked', async () => {
    const { op_id } = await appendOp({ entityKind: 'thing', opType: 'create', payload: { v: 1 } })
    vi.mocked(pushOps).mockResolvedValue({
      results: [{ op_id, status: 'accepted', seq: 5 }],
      head_seq: 5,
    })

    await push()

    const row = await db.outbox.where('op_id').equals(op_id).first()
    expect(row?.state).toBe('acked')
    expect(row?.seq).toBe(5)
  })

  it('rolls back and toasts when an op is rejected', async () => {
    const rollback = vi.fn()
    registerProjector({ kind: 'thing', applyRemote: vi.fn(), rollback })
    const { op_id } = await appendOp({ entityKind: 'thing', opType: 'create', payload: { v: 1 } })
    vi.mocked(pushOps).mockResolvedValue({
      results: [{ op_id, status: 'rejected', reason: 'nope' }],
      head_seq: 0,
    })

    await push()

    const row = await db.outbox.where('op_id').equals(op_id).first()
    expect(row).toBeUndefined()
    expect(rollback).toHaveBeenCalledOnce()
    expect(errorToast).toHaveBeenCalledWith('nope')
  })

  it('applies pulled ops in order and advances last_seq', async () => {
    const applied: number[] = []
    registerProjector({
      kind: 'thing',
      applyRemote: (op: Op) => {
        applied.push(op.seq ?? 0)
      },
      rollback: vi.fn(),
    })
    vi.mocked(pullOps).mockResolvedValue({
      ops: [
        {
          seq: 1,
          op_id: 'a',
          device_uuid: 'd',
          hlc: 'h',
          entity_kind: 'thing',
          entity_uuid: 'e1',
          op_type: 'create',
          payload: {},
        },
        {
          seq: 2,
          op_id: 'b',
          device_uuid: 'd',
          hlc: 'h',
          entity_kind: 'thing',
          entity_uuid: 'e2',
          op_type: 'create',
          payload: {},
        },
      ],
      head_seq: 2,
      next_since: 2,
    })

    await pull()

    expect(applied).toEqual([1, 2])
    expect(await metaRepo.lastSeq()).toBe(2)
  })
})
