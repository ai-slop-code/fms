import { db, type OutboxRow } from '@/db/db'
import { metaRepo } from '@/db/meta'
import type { OpType } from '@/api/sync'
import { nextHlc } from './hlc'

export interface AppendInput {
  entityKind: string
  opType: OpType
  /** Required for update/delete; minted here when omitted (create). */
  entityUUID?: string
  payload: unknown
}

export interface AppendedOp {
  op_id: string
  entity_uuid: string
  hlc: string
}

/**
 * appendOp mints the op_id, the entity_uuid (on create) and the next HLC, then
 * persists a pending outbox row (03-sync-substrate §7 step 1). The caller is
 * responsible for the optimistic local projection write.
 */
export async function appendOp(input: AppendInput): Promise<AppendedOp> {
  const entity_uuid = input.entityUUID ?? crypto.randomUUID()
  const op_id = crypto.randomUUID()
  const prev = await metaRepo.hlc()
  const deviceUUID = await metaRepo.deviceUUID()
  const hlc = nextHlc(prev, deviceUUID.slice(0, 8))
  await metaRepo.setHlc(hlc)

  const row: OutboxRow = {
    op_id,
    entity_kind: input.entityKind,
    entity_uuid,
    op_type: input.opType,
    hlc,
    payload: input.payload,
    state: 'pending',
    created_at: new Date().toISOString(),
  }
  await db.outbox.add(row)
  return { op_id, entity_uuid, hlc }
}

/** Reads all rows still awaiting a successful push. */
export function pendingOps(): Promise<OutboxRow[]> {
  return db.outbox.where('state').equals('pending').sortBy('localId')
}

export async function markInflight(localIds: number[]): Promise<void> {
  await db.outbox.where('localId').anyOf(localIds).modify({ state: 'inflight' })
}

export async function markAcked(opId: string, seq?: number): Promise<void> {
  await db.outbox.where('op_id').equals(opId).modify({ state: 'acked', seq })
}

export async function markRejected(opId: string): Promise<void> {
  await db.outbox.where('op_id').equals(opId).delete()
}

/** Returns inflight rows to pending so a failed push retries next loop. */
export async function resetInflight(): Promise<void> {
  await db.outbox.where('state').equals('inflight').modify({ state: 'pending' })
}
