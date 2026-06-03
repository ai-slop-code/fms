import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import type { ProductRow, TransactionRow } from '@/db/db'

export interface ProductBalance {
  /** Posted balance: opening + Σ posted (signed amount − fee). */
  postedCents: number
  /** Pending balance shown separately (not yet settled). */
  pendingCents: number
}

/**
 * computeProductBalance derives a product's balance from its ledger
 * (05-products-and-ledger §5): posted settles into the balance, pending is
 * shown separately, reverted is excluded, fees are subtracted.
 */
export function computeProductBalance(product: ProductRow, txs: TransactionRow[]): ProductBalance {
  let postedCents = product.opening_balance_cents
  let pendingCents = 0
  for (const t of txs) {
    if (t.deleted) continue
    const signed = t.direction === 'in' ? t.amount_cents : -t.amount_cents
    const net = signed - t.fee_cents
    if (t.status === 'posted') {
      postedCents += net
    } else if (t.status === 'pending') {
      pendingCents += net
    }
    // 'reverted' is excluded entirely.
  }
  return { postedCents, pendingCents }
}

/** Reactive product balance composable. */
export function useProductBalance(
  product: MaybeRefOrGetter<ProductRow | undefined>,
  txs: MaybeRefOrGetter<TransactionRow[]>,
) {
  return computed<ProductBalance>(() => {
    const p = toValue(product)
    if (!p) return { postedCents: 0, pendingCents: 0 }
    return computeProductBalance(p, toValue(txs))
  })
}
