import { api } from './http'
import type { BankRow } from '@/db/db'

interface BanksResponse {
  banks: BankRow[]
}

/** Fetches the read-only bank registry (05-products-and-ledger §6.4). */
export async function fetchBanks(): Promise<BankRow[]> {
  const resp = await api<BanksResponse>('/reference/banks')
  return resp.banks ?? []
}
