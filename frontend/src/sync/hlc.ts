/**
 * Hybrid Logical Clock helper (03-sync-substrate §3, Architecture §7.2). Format
 * `wallMillis-counter-nodeID`; used for deterministic tie-breaking before the
 * server assigns seq. State is persisted in meta so the clock is monotonic
 * across reloads.
 */
export interface HlcState {
  wall: number
  counter: number
}

function parse(prev: string | null): HlcState {
  if (!prev) return { wall: 0, counter: 0 }
  const [wall, counter] = prev.split('-')
  return { wall: Number(wall) || 0, counter: Number(counter) || 0 }
}

/** Returns the next HLC string given the previous one and a stable node id. */
export function nextHlc(prev: string | null, nodeID: string, now = Date.now()): string {
  const last = parse(prev)
  let wall = now
  let counter = 0
  if (last.wall >= wall) {
    wall = last.wall
    counter = last.counter + 1
  }
  return `${wall}-${counter}-${nodeID}`
}
