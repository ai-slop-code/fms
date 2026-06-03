import { pullOps, pushOps, type Op } from '@/api/sync'
import { db } from '@/db/db'
import { metaRepo } from '@/db/meta'
import { useToast } from '@/composables/useToast'
import { getProjector } from './registry'
import { markAcked, markInflight, markRejected, pendingOps } from './outbox'

/**
 * push drains pending outbox rows to POST /api/sync/push and reconciles the
 * results (03-sync-substrate §7 step 2): accepted/duplicate are acked; rejected
 * ops are removed, the owning projector rolls back the optimistic write and the
 * reason is surfaced as a toast.
 */
export async function push(): Promise<void> {
  const pending = await pendingOps()
  if (pending.length === 0) return

  const deviceUUID = await metaRepo.deviceUUID()
  const ops: Op[] = pending.map((row) => ({
    op_id: row.op_id,
    device_uuid: deviceUUID,
    hlc: row.hlc,
    entity_kind: row.entity_kind,
    entity_uuid: row.entity_uuid,
    op_type: row.op_type,
    payload: row.payload,
  }))

  await markInflight(pending.map((row) => row.localId!))

  const { error } = useToast()
  const resp = await pushOps(deviceUUID, ops)

  for (const result of resp.results) {
    if (result.status === 'rejected') {
      const row = pending.find((p) => p.op_id === result.op_id)
      if (row) {
        const projector = getProjector(row.entity_kind)
        await projector?.rollback({
          op_id: row.op_id,
          device_uuid: deviceUUID,
          hlc: row.hlc,
          entity_kind: row.entity_kind,
          entity_uuid: row.entity_uuid,
          op_type: row.op_type,
          payload: row.payload,
        })
      }
      await markRejected(result.op_id)
      error(result.reason ?? 'Change was rejected by the server')
    } else {
      await markAcked(result.op_id, result.seq)
    }
  }
}

/**
 * pull fast-forwards the local projection by applying ops with seq greater than
 * the stored cursor, in seq order, then advances meta.last_seq
 * (03-sync-substrate §7 step 3). Pages until the server has no more ops.
 */
export async function pull(): Promise<void> {
  const deviceUUID = await metaRepo.deviceUUID()

  for (;;) {
    const since = await metaRepo.lastSeq()
    const resp = await pullOps(deviceUUID, since)
    if (resp.ops.length === 0) {
      break
    }

    await db.transaction('rw', db.tables, async () => {
      for (const op of resp.ops) {
        const projector = getProjector(op.entity_kind)
        if (projector) {
          await projector.applyRemote(op)
        }
      }
    })

    await metaRepo.setLastSeq(resp.next_since)
    if (resp.next_since >= resp.head_seq) {
      break
    }
  }
}
