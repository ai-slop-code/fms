import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import type { ProductRow, TransactionRow } from '@/db/db'
import { computeProductBalance } from './useProductBalance'

export interface CreditCardSummary {
  /** Current balance (negative = owed to the bank). */
  outstandingCents: number
  /** Remaining spendable credit = limit − amount owed. */
  availableCreditCents: number
  /** Sum of transactions booked since the last statement day. */
  statementBalanceCents: number
  /** ISO date of the next statement, clamped to day 1..28. */
  nextStatementDate: string | null
  /** ISO date of the next payment due, clamped to day 1..28. */
  nextDueDate: string | null
}

function clampDay(day: number): number {
  return Math.min(Math.max(Math.trunc(day), 1), 28)
}

/** nextDateForDay returns the next occurrence (strictly after `now`) of `day`. */
function nextDateForDay(day: number, now: Date): Date {
  const d = clampDay(day)
  let candidate = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), d))
  if (candidate.getTime() <= now.getTime()) {
    candidate = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, d))
  }
  return candidate
}

/** lastDateForDay returns the most recent occurrence (at or before `now`) of `day`. */
function lastDateForDay(day: number, now: Date): Date {
  const d = clampDay(day)
  let candidate = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), d))
  if (candidate.getTime() > now.getTime()) {
    candidate = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, d))
  }
  return candidate
}

function isoDate(d: Date): string {
  return d.toISOString().slice(0, 10)
}

/**
 * computeCreditCardSummary derives credit-card figures (05-products-and-ledger §5):
 * outstanding balance, available credit, current statement balance, and the next
 * statement/due dates rolled forward from statement_day/due_day (clamped to 28).
 */
export function computeCreditCardSummary(
  product: ProductRow,
  txs: TransactionRow[],
  now: Date = new Date(),
): CreditCardSummary {
  const { postedCents } = computeProductBalance(product, txs)
  const limit = product.credit_limit_cents ?? 0
  const owed = Math.max(0, -postedCents)
  const availableCreditCents = limit - owed

  let statementBalanceCents = 0
  let nextStatementDate: string | null = null
  let nextDueDate: string | null = null

  if (product.statement_day != null) {
    const since = lastDateForDay(product.statement_day, now)
    const sinceIso = isoDate(since)
    for (const t of txs) {
      if (t.deleted || t.status === 'reverted') continue
      if (t.booked_at >= sinceIso) {
        const signed = t.direction === 'in' ? t.amount_cents : -t.amount_cents
        statementBalanceCents += signed - t.fee_cents
      }
    }
    nextStatementDate = isoDate(nextDateForDay(product.statement_day, now))
  }

  if (product.due_day != null) {
    nextDueDate = isoDate(nextDateForDay(product.due_day, now))
  }

  return {
    outstandingCents: postedCents,
    availableCreditCents,
    statementBalanceCents,
    nextStatementDate,
    nextDueDate,
  }
}

/** Reactive credit-card summary composable. */
export function useCreditCardSummary(
  product: MaybeRefOrGetter<ProductRow | undefined>,
  txs: MaybeRefOrGetter<TransactionRow[]>,
  now?: MaybeRefOrGetter<Date>,
) {
  return computed<CreditCardSummary | null>(() => {
    const p = toValue(product)
    if (!p) return null
    return computeCreditCardSummary(p, toValue(txs), now ? toValue(now) : new Date())
  })
}
