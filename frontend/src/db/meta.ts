import { db, type MetaRow } from './db'
import type { User } from '@/api/auth'

const KEY_DEVICE_UUID = 'device_uuid'
const KEY_LAST_SEQ = 'last_seq'
const KEY_HLC = 'hlc'
const KEY_SESSION_USER = 'session_user'

async function getValue<T>(key: string, fallback: T): Promise<T> {
  const row = await db.meta.get(key)
  return row ? (row.value as T) : fallback
}

function setValue(key: string, value: unknown): Promise<string> {
  const row: MetaRow = { key, value }
  return db.meta.put(row)
}

/**
 * metaRepo is the example typed repository (house rule §3.3 / spec §4.1): it
 * owns the device_uuid, the pull cursor (last_seq) and the HLC state.
 */
export const metaRepo = {
  async deviceUUID(): Promise<string> {
    let uuid = await getValue<string | null>(KEY_DEVICE_UUID, null)
    if (!uuid) {
      uuid = crypto.randomUUID()
      await setValue(KEY_DEVICE_UUID, uuid)
    }
    return uuid
  },

  lastSeq(): Promise<number> {
    return getValue<number>(KEY_LAST_SEQ, 0)
  },

  async setLastSeq(seq: number): Promise<void> {
    await setValue(KEY_LAST_SEQ, seq)
  },

  hlc(): Promise<string | null> {
    return getValue<string | null>(KEY_HLC, null)
  },

  async setHlc(hlc: string): Promise<void> {
    await setValue(KEY_HLC, hlc)
  },

  // The last authenticated user, cached so the shell can stay authenticated
  // across an offline reload (offline-first, spec §9).
  cachedUser(): Promise<User | null> {
    return getValue<User | null>(KEY_SESSION_USER, null)
  },

  async setCachedUser(user: User): Promise<void> {
    await setValue(KEY_SESSION_USER, user)
  },

  async clearCachedUser(): Promise<void> {
    await db.meta.delete(KEY_SESSION_USER)
  },
}
