import { ref } from 'vue'
import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ProductRow, RefixPeriodRow } from '@/db/db'

const schedules = ref<Record<string, any>>({})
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
  storeToRefs: () => ({ schedules }),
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
  UiInput: { template: '<input />' },
  UiModal: { template: '<div><slot /><slot name="footer" /></div>' },
  UiMoney: { props: ['amountCents', 'currency'], template: '<span>{{ amountCents }} {{ currency }}</span>' },
  UiTable: { template: '<table><tbody><slot /></tbody></table>' },
}

describe('LoanDetailView', () => {
  beforeEach(() => {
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
          rows: [],
          refix_overview: [
            {
              from_date: '2024-06-01',
              to_date: '2027-05-31',
              annual_rate_bps: 390,
              months_in_effect: 36,
              scheduled_payment_cents: 63265,
              planned_principal_cents: 1482300,
              planned_interest_cents: 792540,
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
        from_date: '2024-06-01',
        to_date: '2027-05-31',
        annual_rate_bps: 390,
        deleted: 0,
        updated_at: '2026-01-01T00:00:00Z',
      },
    ]
  })

  it('renders the refix overview with planned and actual totals', async () => {
    const wrapper = mount(LoanDetailView, { global: { stubs } })
    await Promise.resolve()

    expect(wrapper.text()).toContain('Refix overview')
    expect(wrapper.text()).toContain('36')
    expect(wrapper.text()).toContain('63265 EUR')
    expect(wrapper.text()).toContain('1482300 EUR')
    expect(wrapper.text()).toContain('781200 EUR')
  })
})