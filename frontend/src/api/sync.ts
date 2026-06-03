import { api } from './http'

export type OpType = 'create' | 'update' | 'delete'

/** Op wire shape mirrors backend internal/sync Op (03-sync-substrate §3). */
export interface Op {
  seq?: number
  op_id: string
  device_uuid: string
  hlc: string
  entity_kind: string
  entity_uuid: string
  op_type: OpType
  payload: unknown
  created_at?: string
}

export type PushStatus = 'accepted' | 'rejected' | 'duplicate'

export interface PushResult {
  op_id: string
  status: PushStatus
  seq?: number
  reason?: string
}

export interface PushResponse {
  results: PushResult[]
  head_seq: number
}

export interface PullResponse {
  ops: Op[]
  head_seq: number
  next_since: number
}

export function pushOps(deviceUUID: string, ops: Op[]): Promise<PushResponse> {
  return api('/sync/push', {
    method: 'POST',
    body: JSON.stringify({ device_uuid: deviceUUID, ops }),
  })
}

export function pullOps(deviceUUID: string, since: number): Promise<PullResponse> {
  const params = new URLSearchParams({ device_uuid: deviceUUID, since: String(since) })
  return api(`/sync/pull?${params.toString()}`)
}
