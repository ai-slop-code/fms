<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { storeToRefs } from 'pinia'
import { liveQuery, type Subscription } from 'dexie'
import { useRoute, useRouter } from 'vue-router'
import { useProductsStore } from '@/stores/useProductsStore'
import { useLoansStore, type PaymentInput } from '@/stores/useLoansStore'
import { db, type RefixPeriodRow, type TransactionRow } from '@/db/db'
import LoanFormModal from './LoanFormModal.vue'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiButton from '@/components/ui/UiButton.vue'
import UiCard from '@/components/ui/UiCard.vue'
import UiEmptyState from '@/components/ui/UiEmptyState.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiMoney from '@/components/ui/UiMoney.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import UiTable from '@/components/ui/UiTable.vue'

const route = useRoute()
const router = useRouter()
const productsStore = useProductsStore()
const loansStore = useLoansStore()
const { schedules, scheduleErrors } = storeToRefs(loansStore)

const productUuid = computed(() => String(route.params.uuid))
const product = computed(() => productsStore.getProduct(productUuid.value))
const term = computed(() => loansStore.termFor(productUuid.value))
const refixes = computed(() => loansStore.refixesFor(productUuid.value))
const cached = computed(() => schedules.value[productUuid.value])
const summary = computed(() => cached.value?.schedule.summary)
const rows = computed(() => cached.value?.schedule.rows ?? [])
const refixOverview = computed(() => cached.value?.schedule.refix_overview ?? [])
const scheduleError = computed(() => scheduleErrors.value[productUuid.value])
const isMortgage = computed(() => product.value?.kind === 'mortgage')
const currency = computed(() => product.value?.currency ?? 'EUR')

const refixOverviewSummary = computed(() => {
  const loanSummary = summary.value
  if (!loanSummary || refixOverview.value.length === 0) return null
  return refixOverview.value.reduce(
    (totals, row) => {
      totals.planned_principal_cents += row.planned_principal_cents
      totals.planned_interest_cents += row.planned_interest_cents
      totals.actual_principal_cents += row.actual_principal_cents
      totals.actual_interest_cents += row.actual_interest_cents
      return totals
    },
    {
      average_rate_bps: loanSummary.average_rate_bps,
      planned_principal_cents: 0,
      planned_interest_cents: 0,
      remaining_principal_cents: loanSummary.current_outstanding_cents,
      actual_principal_cents: 0,
      actual_interest_cents: 0,
    },
  )
})

const payments = ref<TransactionRow[]>([])
let paySub: Subscription | null = null

const showTermForm = ref(false)
const showRefixForm = ref(false)
const showPaymentForm = ref(false)

onMounted(async () => {
  productsStore.start()
  loansStore.start()
  paySub = liveQuery(() =>
    db.transactions.where('product_uuid').equals(productUuid.value).toArray(),
  ).subscribe((all) => {
    payments.value = all
      .filter((t) => t.deleted === 0 && t.loan_payment_type)
      .sort((a, b) => b.booked_at.localeCompare(a.booked_at))
  })
  await loansStore.loadSchedule(productUuid.value)
})

onUnmounted(() => {
  paySub?.unsubscribe()
})

function pct(bps: number | undefined | null): string {
  return bps == null ? '—' : `${(bps / 100).toFixed(2)}%`
}

function fmtDate(value: string | undefined): string {
  if (!value) return '—'
  return value.slice(0, 10)
}

function isCurrentOverviewRow(fromDate: string, toDate: string): boolean {
  const today = new Date().toISOString().slice(0, 10)
  return fromDate <= today && today < toDate
}

const termProgress = computed(() => {
  const t = term.value
  const s = summary.value
  if (!t || !s) return 0
  const paid = rows.value.filter((r) => new Date(r.date) <= new Date()).length
  return Math.min(100, Math.round((paid / Math.max(1, rows.value.length)) * 100))
})

// --- Principal vs interest chart (inline SVG, no charting dependency). ---
const CHART_W = 320
const CHART_H = 96
const bars = computed(() => {
  const data = rows.value
  if (data.length === 0) return []
  const maxPayment = Math.max(...data.map((r) => r.payment_cents), 1)
  const barW = CHART_W / data.length
  return data.map((r, i) => {
    const total = r.payment_cents
    const h = (total / maxPayment) * CHART_H
    const principalShare = total === 0 ? 0 : r.principal_cents / total
    const principalH = h * principalShare
    const interestH = h - principalH
    return {
      x: i * barW,
      w: Math.max(barW - 0.3, 0.4),
      interestY: CHART_H - h,
      interestH,
      principalY: CHART_H - principalH,
      principalH,
      extraY: 0,
      extraH: r.extra_cents > 0 ? 4 : 0,
    }
  })
})

// --- Refix editor state ---
const refixFrom = ref('')
const refixTo = ref('')
const refixRate = ref('')
const refixError = ref('')
const editingRefix = ref<RefixPeriodRow | null>(null)

function openAddRefix(): void {
  editingRefix.value = null
  const previous = refixes.value.reduce<RefixPeriodRow | null>((latest, item) => {
    if (!latest || item.to_date > latest.to_date) return item
    return latest
  }, null)
  refixFrom.value = previous?.to_date.slice(0, 10) ?? ''
  refixTo.value = ''
  refixRate.value = ''
  refixError.value = ''
  showRefixForm.value = true
}

function openEditRefix(r: RefixPeriodRow): void {
  editingRefix.value = r
  refixFrom.value = r.from_date.slice(0, 10)
  refixTo.value = r.to_date.slice(0, 10)
  refixRate.value = (r.annual_rate_bps / 100).toFixed(2)
  refixError.value = ''
  showRefixForm.value = true
}

async function saveRefix(): Promise<void> {
  if (!refixFrom.value || !refixTo.value) {
    refixError.value = 'From and to dates are required.'
    return
  }
  if (refixFrom.value >= refixTo.value) {
    refixError.value = 'From date must be before to date.'
    return
  }
  const bps = Math.round(Number(String(refixRate.value).replace(',', '.')) * 100)
  if (!(bps >= 0)) {
    refixError.value = 'Rate must be zero or greater.'
    return
  }
  try {
    if (editingRefix.value) {
      await loansStore.editRefix(editingRefix.value.uuid, {
        from_date: refixFrom.value,
        to_date: refixTo.value,
        annual_rate_bps: bps,
      })
    } else {
      await loansStore.addRefix({
        product_uuid: productUuid.value,
        from_date: refixFrom.value,
        to_date: refixTo.value,
        annual_rate_bps: bps,
      })
    }
    showRefixForm.value = false
    await loansStore.loadSchedule(productUuid.value)
  } catch (err) {
    refixError.value = err instanceof Error ? err.message : 'Failed to save refix period.'
  }
}

async function removeRefix(r: RefixPeriodRow): Promise<void> {
  await loansStore.deleteRefix(r.uuid)
  await loansStore.loadSchedule(productUuid.value)
}

// --- Payment recording state ---
const payDate = ref('')
const payType = ref<'scheduled' | 'extra'>('scheduled')
const payAmount = ref('0')
const payError = ref('')
const paymentTypeOptions = [
  { label: 'Regular scheduled payment', value: 'scheduled' },
  { label: 'Extra down payment', value: 'extra' },
]

function openPayment(): void {
  const nextDate = summary.value?.next_installment_date
  payDate.value = nextDate ? nextDate.slice(0, 10) : new Date().toISOString().slice(0, 10)
  payType.value = 'scheduled'
  payAmount.value = ((summary.value?.monthly_payment_cents ?? 0) / 100).toFixed(2)
  payError.value = ''
  showPaymentForm.value = true
}

function cents(value: string): number {
  return Math.round(Number(String(value).replace(',', '.')) * 100)
}

function scheduledSplit(
  amount: number,
  date: string,
): { principal: number; interest: number } | null {
  const row = rows.value.find((candidate) => candidate.date.slice(0, 10) >= date)
  if (!row) return null
  const interest = Math.min(row.interest_cents, amount)
  return {
    principal: amount - interest,
    interest,
  }
}

async function savePayment(): Promise<void> {
  if (!payDate.value) {
    payError.value = 'Date is required.'
    return
  }
  const amount = cents(payAmount.value)
  if (amount <= 0) {
    payError.value = 'Amount must be greater than 0.'
    return
  }
  const split =
    payType.value === 'extra'
      ? { principal: amount, interest: 0 }
      : scheduledSplit(amount, payDate.value)
  if (!split) {
    payError.value = 'A schedule is required to record a regular payment.'
    return
  }
  const input: PaymentInput = {
    product_uuid: productUuid.value,
    booked_at: new Date(payDate.value).toISOString(),
    currency: currency.value,
    amount_cents: amount,
    principal_cents: split.principal,
    interest_cents: split.interest,
  }
  try {
    if (payType.value === 'extra') {
      await loansStore.recordExtraPayment(input)
    } else {
      await loansStore.recordPayment(input)
    }
    showPaymentForm.value = false
    await loansStore.loadSchedule(productUuid.value)
  } catch (err) {
    payError.value = err instanceof Error ? err.message : 'Failed to record payment.'
  }
}
</script>

<template>
  <div class="loan">
    <header class="loan__head">
      <div>
        <button class="loan__back" @click="router.push('/products')">← Products</button>
        <h1 class="loan__title">{{ product?.name ?? 'Loan' }}</h1>
        <UiBadge variant="neutral">{{ isMortgage ? 'Mortgage' : 'Loan' }}</UiBadge>
      </div>
      <div class="loan__actions">
        <UiButton variant="ghost" @click="showTermForm = true">
          {{ term ? 'Edit term' : 'Set term' }}
        </UiButton>
        <UiButton v-if="term" variant="primary" @click="openPayment">Record payment</UiButton>
      </div>
    </header>

    <UiEmptyState
      v-if="!term"
      title="No loan term yet"
      message="Set the principal, rate and term to compute an amortization schedule."
    />

    <template v-else>
      <p v-if="cached?.stale" class="loan__stale">
        Showing schedule computed {{ fmtDate(cached.computedAt) }} (offline — reconnect to refresh).
      </p>
      <p v-else-if="scheduleError" class="loan__stale">
        {{ scheduleError }}
      </p>
      <p v-else-if="!summary" class="loan__stale">
        Schedule unavailable offline. Reconnect to compute it.
      </p>

      <section v-if="summary" class="loan__summary">
        <UiCard title="Outstanding">
          <UiMoney :amount-cents="summary.current_outstanding_cents" :currency="currency" />
        </UiCard>
        <UiCard title="Monthly payment">
          <UiMoney :amount-cents="summary.monthly_payment_cents" :currency="currency" />
        </UiCard>
        <UiCard title="Payoff date">
          <span>{{ fmtDate(summary.payoff_date) }}</span>
        </UiCard>
        <UiCard title="Current rate">
          <span>{{ pct(summary.current_rate_bps) }}</span>
        </UiCard>
        <UiCard title="Average rate">
          <span>{{ pct(summary.average_rate_bps) }}</span>
        </UiCard>
        <UiCard title="Total interest">
          <UiMoney :amount-cents="summary.total_interest_cents" :currency="currency" />
        </UiCard>
      </section>

      <section v-if="summary" class="loan__progress">
        <div class="loan__progress-bar">
          <div class="loan__progress-fill" :style="{ width: `${termProgress}%` }" />
        </div>
        <span class="loan__progress-label">{{ termProgress }}% of term elapsed</span>
      </section>

      <section v-if="bars.length" class="loan__chart">
        <h2 class="loan__section-title">Principal vs interest</h2>
        <svg
          class="loan__svg"
          :viewBox="`0 0 ${CHART_W} ${CHART_H}`"
          preserveAspectRatio="none"
          role="img"
          aria-label="Per-period principal versus interest"
        >
          <rect
            v-for="(b, i) in bars"
            :key="`p${i}`"
            :x="b.x"
            :y="b.principalY"
            :width="b.w"
            :height="b.principalH"
            class="loan__bar loan__bar--principal"
          />
          <rect
            v-for="(b, i) in bars"
            :key="`i${i}`"
            :x="b.x"
            :y="b.interestY"
            :width="b.w"
            :height="b.interestH"
            class="loan__bar loan__bar--interest"
          />
          <rect
            v-for="(b, i) in bars"
            :key="`e${i}`"
            :x="b.x"
            :y="b.extraY"
            :width="b.w"
            :height="b.extraH"
            class="loan__bar loan__bar--extra"
          />
        </svg>
        <div class="loan__legend">
          <span class="loan__legend-item"
            ><i class="loan__swatch loan__swatch--principal" /> Principal</span
          >
          <span class="loan__legend-item"
            ><i class="loan__swatch loan__swatch--interest" /> Interest</span
          >
          <span class="loan__legend-item"
            ><i class="loan__swatch loan__swatch--extra" /> Extra</span
          >
        </div>
      </section>

      <section v-if="isMortgage" class="loan__refixes">
        <div class="loan__section-head">
          <h2 class="loan__section-title">Refix periods</h2>
          <UiButton variant="ghost" @click="openAddRefix">Add refix</UiButton>
        </div>
        <UiEmptyState
          v-if="refixes.length === 0"
          title="No refix periods"
          message="Add fixed-rate windows to drive the schedule."
        />
        <UiTable v-else :columns="['From', 'To', 'Rate', '']">
          <tr v-for="r in refixes" :key="r.uuid">
            <td>{{ fmtDate(r.from_date) }}</td>
            <td>{{ fmtDate(r.to_date) }}</td>
            <td>{{ pct(r.annual_rate_bps) }}</td>
            <td class="loan__row-actions">
              <UiButton variant="ghost" @click="openEditRefix(r)">Edit</UiButton>
              <UiButton variant="ghost" @click="removeRefix(r)">Delete</UiButton>
            </td>
          </tr>
        </UiTable>

        <div class="loan__section-head loan__section-head--overview">
          <h2 class="loan__section-title">Refix overview</h2>
        </div>
        <UiEmptyState
          v-if="refixOverview.length === 0"
          title="No refix overview yet"
          message="Add at least one refix period to see planned and actual totals."
        />
        <UiTable
          v-else
          :columns="[
            'From',
            'To',
            'Rate',
            'Months',
            'Scheduled payment',
            'Planned principal',
            'Planned interest',
            'Principal left / paid',
            'Actual principal',
            'Actual interest',
          ]"
        >
          <tr
            v-for="row in refixOverview"
            :key="`${row.from_date}-${row.to_date}`"
            :class="{
              'loan__overview-row--current': isCurrentOverviewRow(row.from_date, row.to_date),
            }"
          >
            <td>{{ fmtDate(row.from_date) }}</td>
            <td>{{ fmtDate(row.to_date) }}</td>
            <td>{{ pct(row.annual_rate_bps) }}</td>
            <td>{{ row.months_in_effect }}</td>
            <td><UiMoney :amount-cents="row.scheduled_payment_cents" :currency="currency" /></td>
            <td><UiMoney :amount-cents="row.planned_principal_cents" :currency="currency" /></td>
            <td><UiMoney :amount-cents="row.planned_interest_cents" :currency="currency" /></td>
            <td>
              <UiMoney :amount-cents="row.remaining_principal_cents" :currency="currency" />
              <span class="loan__muted">({{ pct(row.principal_paid_bps) }})</span>
            </td>
            <td><UiMoney :amount-cents="row.actual_principal_cents" :currency="currency" /></td>
            <td><UiMoney :amount-cents="row.actual_interest_cents" :currency="currency" /></td>
          </tr>
          <tr v-if="refixOverviewSummary" class="loan__overview-row--summary">
            <td>Summary</td>
            <td>Paid so far</td>
            <td>{{ pct(refixOverviewSummary.average_rate_bps) }}</td>
            <td>&mdash;</td>
            <td>&mdash;</td>
            <td>
              <UiMoney
                :amount-cents="refixOverviewSummary.planned_principal_cents"
                :currency="currency"
              />
            </td>
            <td>
              <UiMoney
                :amount-cents="refixOverviewSummary.planned_interest_cents"
                :currency="currency"
              />
            </td>
            <td>
              <UiMoney
                :amount-cents="refixOverviewSummary.remaining_principal_cents"
                :currency="currency"
              />
            </td>
            <td>
              <UiMoney
                :amount-cents="refixOverviewSummary.actual_principal_cents"
                :currency="currency"
              />
            </td>
            <td>
              <UiMoney
                :amount-cents="refixOverviewSummary.actual_interest_cents"
                :currency="currency"
              />
            </td>
          </tr>
        </UiTable>
      </section>

      <section class="loan__payments">
        <h2 class="loan__section-title">Payments</h2>
        <UiEmptyState
          v-if="payments.length === 0"
          title="No payments recorded"
          message="Record a scheduled or extra payment to track your balance."
        />
        <UiTable v-else :columns="['Date', 'Type', 'Principal', 'Interest', 'Amount']">
          <tr v-for="p in payments" :key="p.uuid">
            <td>{{ fmtDate(p.booked_at) }}</td>
            <td>
              <UiBadge :variant="p.loan_payment_type === 'extra' ? 'success' : 'neutral'">
                {{ p.loan_payment_type === 'extra' ? 'Extra' : 'Scheduled' }}
              </UiBadge>
            </td>
            <td><UiMoney :amount-cents="p.loan_principal_cents ?? 0" :currency="p.currency" /></td>
            <td><UiMoney :amount-cents="p.loan_interest_cents ?? 0" :currency="p.currency" /></td>
            <td><UiMoney :amount-cents="p.amount_cents" :currency="p.currency" /></td>
          </tr>
        </UiTable>
      </section>
    </template>

    <LoanFormModal
      v-model:open="showTermForm"
      :product-uuid="productUuid"
      :term="term"
      @saved="loansStore.loadSchedule(productUuid)"
    />

    <UiModal
      v-model:open="showRefixForm"
      :title="editingRefix ? 'Edit refix period' : 'Add refix period'"
    >
      <form class="loan-modal" @submit.prevent="saveRefix">
        <UiInput v-model="refixFrom" label="From date" type="date" />
        <UiInput v-model="refixTo" label="To date" type="date" />
        <UiInput v-model="refixRate" label="Annual rate %" type="number" />
        <p v-if="refixError" class="loan-modal__error">{{ refixError }}</p>
      </form>
      <template #footer>
        <UiButton variant="ghost" @click="showRefixForm = false">Cancel</UiButton>
        <UiButton variant="primary" @click="saveRefix">Save</UiButton>
      </template>
    </UiModal>

    <UiModal v-model:open="showPaymentForm" title="Record payment">
      <form class="loan-modal" @submit.prevent="savePayment">
        <UiInput v-model="payDate" label="Date" type="date" />
        <UiSelect v-model="payType" label="Payment type" :options="paymentTypeOptions" />
        <UiInput v-model="payAmount" label="Amount" type="number" />
        <p v-if="payError" class="loan-modal__error">{{ payError }}</p>
      </form>
      <template #footer>
        <UiButton variant="ghost" @click="showPaymentForm = false">Cancel</UiButton>
        <UiButton variant="primary" @click="savePayment">Record</UiButton>
      </template>
    </UiModal>
  </div>
</template>

<style scoped>
.loan {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.loan__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--space-4);
}

.loan__back {
  background: none;
  border: none;
  color: var(--color-text-muted);
  cursor: pointer;
  padding: 0;
  font-size: var(--text-sm);
}

.loan__title {
  margin: var(--space-1) 0;
  font-size: var(--text-xl);
}

.loan__actions {
  display: flex;
  gap: var(--space-2);
}

.loan__stale {
  margin: 0;
  color: var(--color-text-muted);
  font-size: var(--text-sm);
}

.loan__summary {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: var(--space-4);
}

.loan__progress {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.loan__progress-bar {
  flex: 1;
  height: 8px;
  background: var(--color-border);
  border-radius: var(--radius-md);
  overflow: hidden;
}

.loan__progress-fill {
  height: 100%;
  background: var(--color-success);
}

.loan__progress-label {
  font-size: var(--text-sm);
  color: var(--color-text-muted);
}

.loan__section-title {
  margin: 0;
  font-size: var(--text-lg);
  color: var(--color-text-muted);
}

.loan__section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: var(--space-3);
}

.loan__section-head--overview {
  margin-top: var(--space-4);
}

.loan__svg {
  width: 100%;
  height: 120px;
  margin-top: var(--space-3);
}

.loan__bar--principal {
  fill: var(--color-success);
}

.loan__bar--interest {
  fill: var(--color-danger);
}

.loan__bar--extra {
  fill: var(--color-success);
  opacity: 0.55;
}

.loan__legend {
  display: flex;
  gap: var(--space-4);
  margin-top: var(--space-2);
  font-size: var(--text-sm);
  color: var(--color-text-muted);
}

.loan__legend-item {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
}

.loan__swatch {
  width: 12px;
  height: 12px;
  border-radius: 2px;
  display: inline-block;
}

.loan__swatch--principal {
  background: var(--color-success);
}

.loan__swatch--interest {
  background: var(--color-danger);
}

.loan__swatch--extra {
  background: color-mix(in srgb, var(--color-success) 55%, transparent);
}

.loan__row-actions {
  display: flex;
  gap: var(--space-2);
}

.loan__overview-row--current {
  background: color-mix(in srgb, var(--color-success) 8%, transparent);
}

.loan__overview-row--summary {
  font-weight: 600;
}

.loan__muted {
  color: var(--color-text-muted);
  margin-left: var(--space-1);
}

.loan-modal {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.loan-modal__error {
  margin: 0;
  color: var(--color-danger);
  font-size: var(--text-sm);
}
</style>
