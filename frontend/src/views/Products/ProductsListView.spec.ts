import { ref } from 'vue'
import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ProductRow } from '@/db/db'

interface ProductScheduleSummary {
  original_principal_cents: number
  current_outstanding_cents: number
  next_installment_date: string | null
  current_refix_end_date: string | null
}

const currentAccounts = ref<ProductRow[]>([])
const creditCards = ref<ProductRow[]>([])
const loans = ref<ProductRow[]>([])
const mortgages = ref<ProductRow[]>([])
const savingsProducts = ref<ProductRow[]>([])
const schedules = ref<Record<string, { schedule: { summary: ProductScheduleSummary } }>>({})

const start = vi.fn()
const loadBanks = vi.fn().mockResolvedValue(undefined)
const loadSchedule = vi.fn().mockResolvedValue(undefined)

vi.mock('pinia', () => ({
  storeToRefs: (store: { __type: string }) =>
    store.__type === 'products'
      ? { currentAccounts, creditCards, loans, mortgages, savingsProducts }
      : { schedules },
}))

vi.mock('vue-router', () => ({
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
  useProductsStore: () => ({ __type: 'products', start, loadBanks }),
}))

vi.mock('@/stores/useLoansStore', () => ({
  useLoansStore: () => ({ __type: 'loans', start: vi.fn(), loadSchedule }),
}))

vi.mock('@/stores/useSavingsStore', () => ({
  useSavingsStore: () => ({
    start: vi.fn(),
    summaryForProduct: () => ({ targetCents: 900000, progressPercent: 25 }),
  }),
}))

vi.mock('@/db/db', () => ({
  db: { transactions: { where: () => ({ equals: () => ({ toArray: () => [] }) }) } },
}))

import ProductsListView from './ProductsListView.vue'

const loanProduct: ProductRow = {
  uuid: 'loan-1',
  kind: 'loan',
  name: 'Car loan',
  bank_code: 'vub',
  currency: 'EUR',
  opening_balance_cents: 0,
  iban: null,
  credit_limit_cents: null,
  statement_day: null,
  due_day: null,
  deleted: 0,
  updated_at: '2026-01-01T00:00:00Z',
}

const stubs = {
  UiButton: { template: '<button><slot /></button>' },
  UiCard: { props: ['title'], template: '<section><h2>{{ title }}</h2><slot /></section>' },
  UiBadge: { template: '<span><slot /></span>' },
  UiEmptyState: { props: ['title', 'message'], template: '<div>{{ title }} {{ message }}</div>' },
  UiMoney: {
    props: ['amountCents', 'currency'],
    template: '<span>{{ amountCents }} {{ currency }}</span>',
  },
  ProductFormModal: { template: '<div />' },
}

describe('ProductsListView', () => {
  beforeEach(() => {
    currentAccounts.value = []
    creditCards.value = []
    loans.value = [loanProduct]
    mortgages.value = []
    savingsProducts.value = []
    schedules.value = {
      'loan-1': {
        schedule: {
          summary: {
            original_principal_cents: 12000000,
            current_outstanding_cents: 10924000,
            next_installment_date: '2026-07-15',
            current_refix_end_date: null,
          },
        },
      },
    }
    start.mockReset()
    loadBanks.mockClear()
    loadSchedule.mockClear()
  })

  it('renders debt summary fields for loan cards', async () => {
    const wrapper = mount(ProductsListView, { global: { stubs } })
    await Promise.resolve()

    expect(wrapper.text()).toContain('Total principal')
    expect(wrapper.text()).toContain('12000000 EUR')
    expect(wrapper.text()).toContain('Outstanding')
    expect(wrapper.text()).toContain('10924000 EUR')
    expect(wrapper.text()).toContain('Next installment')
    expect(wrapper.text()).toContain('2026-07-15')
    expect(loadSchedule).toHaveBeenCalledWith('loan-1')
  })
})
