import { ref } from 'vue'
import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LoanSchedule } from '@/api/loans'
import type { ProductRow, RefixPeriodRow } from '@/db/db'

const schedules = ref<
  Record<string, { schedule: LoanSchedule; computedAt: string; stale: boolean }>
>({})
const scheduleErrors = ref<Record<string, string>>({})
const refixes = ref<RefixPeriodRow[]>([])

const product: ProductRow = {
  uuid: 'mortgage-1',
  kind: 'mortgage',
  name: 'Home',
  bank_code: 'slsp',
  currency: 'EUR',
  opening_balance_cents: 0,
  iban: null,
  credit_limit_cents: null,
  statement_day: null,
  due_day: null,
  deleted: 0,
  updated_at: '2026-01-01T00:00:00Z',
}

const productsStore = {
  start: vi.fn(),
  getProduct: vi.fn(() => product),
}

const loansStore = {
  start: vi.fn(),
  loadSchedule: vi.fn().mockResolvedValue(undefined),
  termFor: vi.fn(() => ({ product_uuid: 'mortgage-1' })),
  refixesFor: vi.fn(() => refixes.value),
  editRefix: vi.fn(),
  addRefix: vi.fn(),
  deleteRefix: vi.fn(),
  recordExtraPayment: vi.fn(),
  recordPayment: vi.fn(),
}

vi.mock('pinia', () => ({
  storeToRefs: () => ({ schedules, scheduleErrors }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { uuid: 'mortgage-1' } }),
  useRouter: () => ({ push: vi.fn() }),
}))

vi.mock('dexie', () => ({
  liveQuery: (fn: () => unknown[]) => ({
    subscribe: (next: (value: unknown[]) => void) => {
      next(fn())
      return { unsubscribe: vi.fn() }
    },
  }),
}))

vi.mock('@/stores/useProductsStore', () => ({
  useProductsStore: () => productsStore,
}))

vi.mock('@/stores/useLoansStore', () => ({
  useLoansStore: () => loansStore,
}))

vi.mock('@/db/db', () => ({
  db: { transactions: { where: () => ({ equals: () => ({ toArray: () => [] }) }) } },
}))

import LoanDetailView from './LoanDetailView.vue'

const stubs = {
  LoanFormModal: { template: '<div />' },
  UiBadge: { template: '<span><slot /></span>' },
  UiButton: { template: '<button><slot /></button>' },
  UiCard: { props: ['title'], template: '<section><h2>{{ title }}</h2><slot /></section>' },
  UiEmptyState: { props: ['title', 'message'], template: '<div>{{ title }} {{ message }}</div>' },
  UiInput: {
    props: ['modelValue'],
    emits: ['update:modelValue'],
    template:
      '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
  },
  UiModal: { props: ['open'], template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
  UiMoney: {
    props: ['amountCents', 'currency'],
    template: '<span>{{ amountCents }} {{ currency }}</span>',
  },
  UiSelect: {
    props: ['modelValue', 'options'],
    emits: ['update:modelValue'],
    template:
      '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><option v-for="opt in options" :key="opt.value" :value="opt.value">{{ opt.label }}</option></select>',
  },
  UiTable: { template: '<table><tbody><slot /></tbody></table>' },
}

describe('LoanDetailView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    scheduleErrors.value = {}
    schedules.value = {
      'mortgage-1': {
        schedule: {
          summary: {
            original_principal_cents: 12000000,
            monthly_payment_cents: 63265,
            payoff_date: '2046-01-15',
            total_interest_cents: 5000000,
            current_outstanding_cents: 10924000,
            current_rate_bps: 390,
            average_rate_bps: 410,
            next_installment_date: '2026-07-15',
            current_refix_end_date: '2028-05-31',
          },
          rows: [
            {
              period: 1,
              date: '2026-07-15',
              payment_cents: 63265,
              principal_cents: 50000,
              interest_cents: 13265,
              extra_cents: 0,
              balance_cents: 10874000,
              annual_rate_bps: 390,
            },
          ],
          refix_overview: [
            {
              from_date: '2023-05-10',
              to_date: '2026-05-10',
              annual_rate_bps: 89,
              months_in_effect: 36,
              scheduled_payment_cents: 39470,
              planned_principal_cents: 644604,
              planned_interest_cents: 112345,
              remaining_principal_cents: 776316,
              principal_paid_bps: 4537,
              actual_principal_cents: 320000,
              actual_interest_cents: 50200,
            },
            {
              from_date: '2026-05-10',
              to_date: '2029-05-10',
              annual_rate_bps: 309,
              months_in_effect: 36,
              scheduled_payment_cents: 39470,
              planned_principal_cents: 1482300,
              planned_interest_cents: 792540,
              remaining_principal_cents: 0,
              principal_paid_bps: 10000,
              actual_principal_cents: 1500000,
              actual_interest_cents: 781200,
            },
          ],
        },
        computedAt: '2026-01-01T00:00:00Z',
        stale: false,
      },
    }
    refixes.value = [
      {
        uuid: 'r1',
        product_uuid: 'mortgage-1',
        from_date: '2026-05-10',
        to_date: '2029-05-10',
        annual_rate_bps: 309,
        deleted: 0,
        updated_at: '2026-01-01T00:00:00Z',
      },
    ]
  })

  it('renders the refix overview with planned and actual totals', async () => {
    const wrapper = mount(LoanDetailView, { global: { stubs } })
    await Promise.resolve()

    expect(wrapper.text()).toContain('Refix overview')
    expect(wrapper.text()).toContain('2023-05-10')
    expect(wrapper.text()).toContain('36')
    expect(wrapper.text()).toContain('39470 EUR')
    expect(wrapper.text()).toContain('1482300 EUR')
    expect(wrapper.text()).toContain('776316 EUR')
    expect(wrapper.text()).toContain('45.37%')
    expect(wrapper.text()).toContain('781200 EUR')
    expect(wrapper.text()).toContain('Summary')
    expect(wrapper.text()).toContain('Paid so far')
    expect(wrapper.text()).toContain('1820000 EUR')
    expect(wrapper.text()).toContain('831400 EUR')
  })

  it('keeps extra repayments from flattening scheduled chart bars', async () => {
    schedules.value['mortgage-1'].schedule.rows.push({
      period: 2,
      date: '2026-08-15',
      payment_cents: 63265,
      principal_cents: 50163,
      interest_cents: 13102,
      extra_cents: 2500000,
      balance_cents: 8333837,
      annual_rate_bps: 390,
    })

    const wrapper = mount(LoanDetailView, { global: { stubs } })
    await Promise.resolve()

    const principalBars = wrapper.findAll('.loan__bar--principal')
    const interestBars = wrapper.findAll('.loan__bar--interest')
    const extraBars = wrapper.findAll('.loan__bar--extra')

    expect(Number(principalBars[0].attributes('height'))).toBeGreaterThan(75)
    expect(Number(interestBars[0].attributes('height'))).toBeGreaterThan(20)
    expect(extraBars[0].attributes('height')).toBe('0')
    expect(extraBars[1].attributes('height')).toBe('4')
  })

  it('defaults a new refix from date to the previous refix to date', async () => {
    refixes.value.push({
      uuid: 'r2',
      product_uuid: 'mortgage-1',
      from_date: '2029-05-10',
      to_date: '2032-05-10',
      annual_rate_bps: 415,
      deleted: 0,
      updated_at: '2026-01-01T00:00:00Z',
    })

    const wrapper = mount(LoanDetailView, { global: { stubs } })
    await Promise.resolve()
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Add refix')!
      .trigger('click')

    expect((wrapper.find('input').element as HTMLInputElement).value).toBe('2032-05-10')
  })

  it('records a scheduled payment from amount and inferred schedule split', async () => {
    const wrapper = mount(LoanDetailView, { global: { stubs } })
    await Promise.resolve()
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Record payment')!
      .trigger('click')
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Record')!
      .trigger('click')

    expect(loansStore.recordPayment).toHaveBeenCalledWith({
      product_uuid: 'mortgage-1',
      booked_at: '2026-07-15T00:00:00.000Z',
      currency: 'EUR',
      amount_cents: 63265,
      principal_cents: 50000,
      interest_cents: 13265,
    })
    expect(loansStore.recordExtraPayment).not.toHaveBeenCalled()
  })

  it('records an extra down payment as all principal', async () => {
    const wrapper = mount(LoanDetailView, { global: { stubs } })
    await Promise.resolve()
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Record payment')!
      .trigger('click')
    await wrapper.find('select').setValue('extra')
    await wrapper.findAll('input')[1].setValue('1000')
    await wrapper
      .findAll('button')
      .find((button) => button.text() === 'Record')!
      .trigger('click')

    expect(loansStore.recordExtraPayment).toHaveBeenCalledWith({
      product_uuid: 'mortgage-1',
      booked_at: '2026-07-15T00:00:00.000Z',
      currency: 'EUR',
      amount_cents: 100000,
      principal_cents: 100000,
      interest_cents: 0,
    })
    expect(loansStore.recordPayment).not.toHaveBeenCalled()
  })
})
