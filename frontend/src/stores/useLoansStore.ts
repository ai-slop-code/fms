import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { liveQuery, type Subscription } from 'dexie'
import {
  db,
  type LoanTermRow,
  type RefixPeriodRow,
  type LoanMethod,
  type LoanPaymentType,
} from '@/db/db'
import { appendOp } from '@/sync/outbox'
import { recordSnapshot } from '@/sync/projectors'
import { triggerAfterWrite } from '@/sync/engine'
import { fetchLoanSchedule, type LoanSchedule } from '@/api/loans'
import { ApiRequestError } from '@/api/http'
import { buildLocalLoanSchedule } from '@/lib/loanSchedule'

export interface LoanTermInput {
  product_uuid: string
  principal_cents: number
  annual_rate_bps?: number | null
  term_months: number
  start_date: string
  amortization: LoanMethod
  payment_day?: number | null
  property_uuid?: string | null
}

export interface RefixInput {
  product_uuid: string
  from_date: string
  to_date: string
  annual_rate_bps: number
}

export interface PaymentInput {
  product_uuid: string
  booked_at: string
  currency: string
  amount_cents: number
  principal_cents: number
  interest_cents: number
}

/** A schedule cached in memory with the moment it was computed (offline hint). */
export interface CachedSchedule {
  schedule: LoanSchedule
  computedAt: string
  stale: boolean
}

/**
 * useLoansStore owns the loan_term and loan_refix projections plus the loan
 * payment mutations (06-loans-and-mortgages §5). Each mutation appends an op to
 * the outbox and optimistically writes Dexie; the loan projectors roll back on
 * a server rejection using the snapshot recorded here. Amortization schedules
 * are fetched online from the server and cached so the detail view still renders
 * (marked stale) while offline.
 */
export const useLoansStore = defineStore('loans', () => {
  const terms = ref<LoanTermRow[]>([])
  const refixes = ref<RefixPeriodRow[]>([])
  const schedules = ref<Record<string, CachedSchedule>>({})
  const scheduleErrors = ref<Record<string, string>>({})
  let termsSub: Subscription | null = null
  let refixesSub: Subscription | null = null

  function start(): void {
    if (termsSub) return
    termsSub = liveQuery(() => db.loan_terms.where('deleted').equals(0).toArray()).subscribe(
      (rows) => {
        terms.value = rows
      },
    )
    refixesSub = liveQuery(() =>
      db.loan_refix_periods.where('deleted').equals(0).toArray(),
    ).subscribe((rows) => {
      refixes.value = rows
    })
  }

  function stop(): void {
    termsSub?.unsubscribe()
    refixesSub?.unsubscribe()
    termsSub = null
    refixesSub = null
  }

  function termFor(productUUID: string): LoanTermRow | undefined {
    return terms.value.find((t) => t.product_uuid === productUUID)
  }

  function refixesFor(productUUID: string): RefixPeriodRow[] {
    return refixes.value
      .filter((r) => r.product_uuid === productUUID)
      .sort((a, b) => a.from_date.localeCompare(b.from_date))
  }

  function scheduleFor(productUUID: string): CachedSchedule | undefined {
    return schedules.value[productUUID]
  }

  async function setTerm(input: LoanTermInput): Promise<string> {
    const { entity_uuid } = await appendOp({
      entityKind: 'loan_term',
      opType: 'create',
      payload: input,
    })
    const row: LoanTermRow = {
      uuid: entity_uuid,
      deleted: 0,
      updated_at: new Date().toISOString(),
      ...input,
    }
    await db.loan_terms.put(row)
    triggerAfterWrite()
    return entity_uuid
  }

  async function updateTerm(uuid: string, patch: Partial<LoanTermInput>): Promise<void> {
    const prev = await db.loan_terms.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'loan_term',
      opType: 'update',
      entityUUID: uuid,
      payload: patch,
    })
    recordSnapshot(op_id, prev)
    await db.loan_terms.update(uuid, { ...patch, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function addRefix(input: RefixInput): Promise<string> {
    const { entity_uuid } = await appendOp({
      entityKind: 'loan_refix',
      opType: 'create',
      payload: input,
    })
    const row: RefixPeriodRow = {
      uuid: entity_uuid,
      deleted: 0,
      updated_at: new Date().toISOString(),
      ...input,
    }
    await db.loan_refix_periods.put(row)
    triggerAfterWrite()
    return entity_uuid
  }

  async function editRefix(uuid: string, patch: Partial<RefixInput>): Promise<void> {
    const prev = await db.loan_refix_periods.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'loan_refix',
      opType: 'update',
      entityUUID: uuid,
      payload: patch,
    })
    recordSnapshot(op_id, prev)
    await db.loan_refix_periods.update(uuid, { ...patch, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function deleteRefix(uuid: string): Promise<void> {
    const prev = await db.loan_refix_periods.get(uuid)
    const { op_id } = await appendOp({
      entityKind: 'loan_refix',
      opType: 'delete',
      entityUUID: uuid,
      payload: {},
    })
    recordSnapshot(op_id, prev)
    await db.loan_refix_periods.update(uuid, { deleted: 1, updated_at: new Date().toISOString() })
    triggerAfterWrite()
  }

  async function recordLoanPayment(input: PaymentInput, type: LoanPaymentType): Promise<string> {
    const payload = {
      product_uuid: input.product_uuid,
      booked_at: input.booked_at,
      direction: 'out' as const,
      amount_cents: input.amount_cents,
      currency: input.currency,
      status: 'posted' as const,
      loan_principal_cents: input.principal_cents,
      loan_interest_cents: input.interest_cents,
      loan_payment_type: type,
    }
    const { entity_uuid } = await appendOp({
      entityKind: 'transaction',
      opType: 'create',
      payload,
    })
    await db.transactions.put({
      uuid: entity_uuid,
      fee_cents: 0,
      source: 'manual',
      deleted: 0,
      updated_at: new Date().toISOString(),
      ...payload,
    })
    triggerAfterWrite()
    return entity_uuid
  }

  /** recordPayment books a scheduled payment with its principal/interest split. */
  function recordPayment(input: PaymentInput): Promise<string> {
    return recordLoanPayment(input, 'scheduled')
  }

  /** recordExtraPayment books an extra repayment (all principal). */
  function recordExtraPayment(input: Omit<PaymentInput, 'interest_cents'>): Promise<string> {
    return recordLoanPayment({ ...input, interest_cents: 0 }, 'extra')
  }

  /**
   * loadSchedule fetches the server-computed schedule when online and caches it.
   * Offline (or on transport failure) it keeps the last cached schedule and
   * marks it stale so the view can show a "computed earlier" hint.
   */
  async function loadSchedule(productUUID: string): Promise<void> {
    try {
      const schedule = await fetchLoanSchedule(productUUID)
      schedules.value = {
        ...schedules.value,
        [productUUID]: { schedule, computedAt: new Date().toISOString(), stale: false },
      }
      scheduleErrors.value = Object.fromEntries(
        Object.entries(scheduleErrors.value).filter(([uuid]) => uuid !== productUUID),
      )
    } catch (error) {
      const cached = schedules.value[productUUID]
      const localTerm = await db.loan_terms
        .where('product_uuid')
        .equals(productUUID)
        .filter((row) => row.deleted === 0)
        .first()
      if (localTerm) {
        const [localRefixes, localPayments] = await Promise.all([
          db.loan_refix_periods
            .where('product_uuid')
            .equals(productUUID)
            .filter((row) => row.deleted === 0)
            .sortBy('from_date'),
          db.transactions
            .where('product_uuid')
            .equals(productUUID)
            .filter((row) => row.deleted === 0 && !!row.loan_payment_type)
            .toArray(),
        ])
        const schedule = buildLocalLoanSchedule(localTerm, localRefixes, localPayments)
        schedules.value = {
          ...schedules.value,
          [productUUID]: { schedule, computedAt: new Date().toISOString(), stale: true },
        }
        scheduleErrors.value = Object.fromEntries(
          Object.entries(scheduleErrors.value).filter(([uuid]) => uuid !== productUUID),
        )
        return
      }
      if (error instanceof ApiRequestError && error.status !== 0) {
        scheduleErrors.value = {
          ...scheduleErrors.value,
          [productUUID]: error.message,
        }
        return
      }
      if (cached) {
        schedules.value = {
          ...schedules.value,
          [productUUID]: { ...cached, stale: true },
        }
      }
    }
  }

  const loanProducts = computed(() => terms.value.map((t) => t.product_uuid))

  return {
    terms,
    refixes,
    schedules,
    scheduleErrors,
    loanProducts,
    start,
    stop,
    termFor,
    refixesFor,
    scheduleFor,
    setTerm,
    updateTerm,
    addRefix,
    editRefix,
    deleteRefix,
    recordPayment,
    recordExtraPayment,
    loadSchedule,
  }
})
