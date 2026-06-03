import type { Op } from '@/api/sync'

/**
 * A Projector owns one entity kind's local Dexie projection. Feature stores
 * register one so the sync engine can apply pulled ops and roll back rejected
 * optimistic writes without importing domain code (03-sync-substrate §7).
 */
export interface Projector {
  kind: string
  /** Apply a server-ordered op pulled from the op-log to the local projection. */
  applyRemote(op: Op): Promise<void> | void
  /** Undo a locally-applied optimistic op the server rejected. */
  rollback(op: Op): Promise<void> | void
}

const projectors = new Map<string, Projector>()

export function registerProjector(p: Projector): void {
  projectors.set(p.kind, p)
}

export function getProjector(kind: string): Projector | undefined {
  return projectors.get(kind)
}

/** Test-only reset of the registry. */
export function clearProjectors(): void {
  projectors.clear()
}
