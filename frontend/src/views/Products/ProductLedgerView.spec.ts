import { mount } from '@vue/test-utils'
import { ref } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ProductRow, TransactionRow } from '@/db/db'

const filters = ref({ from: '', to: '', direction: '', status: '', search: '' })
const filtered = ref<TransactionRow[]>([])
const transactions = ref<TransactionRow[]>([])

const getProduct = vi.fn()
const start = vi.fn()
const setProduct = vi.fn()
const stop = vi.fn()
const deleteTransaction = vi.fn()

vi.mock('pinia', () => ({
  storeToRefs: () => ({ filters, filtered, transactions }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { uuid: 'product-1' } }),
}))

vi.mock('@/stores/useProductsStore', () => ({
  useProductsStore: () => ({ getProduct, start }),
}))

vi.mock('@/stores/useLedgerStore', () => ({
  useLedgerStore: () => ({ setProduct, stop, deleteTransaction }),
}))

import ProductLedgerView from './ProductLedgerView.vue'

const product: ProductRow = {
  uuid: 'product-1',
  kind: 'current',
  name: 'Main',
  bank_code: 'revolut',
  currency: 'EUR',
  opening_balance_cents: 50000,
  iban: null,
  credit_limit_cents: null,
  statement_day: null,
  due_day: null,
  deleted: 0,
  updated_at: '2026-01-01T00:00:00Z',
}

function tx(overrides: Partial<TransactionRow>): TransactionRow {
  return {
    uuid: crypto.randomUUID(),
    product_uuid: product.uuid,
    booked_at: '2026-01-01T00:00:00Z',
    direction: 'out',
    amount_cents: 1234,
    currency: 'EUR',
    status: 'posted',
    counterparty: 'Bolt',
    description: null,
    fee_cents: 0,
    source: 'manual',
    deleted: 0,
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

const stubs = {
  TransactionFormModal: { template: '<div class="tx-form-stub" />' },
  TransactionImportModal: {
    props: ['open', 'product'],
    template: '<div class="tx-import-stub" :data-open="String(open)">{{ product.name }}</div>',
  },
  UiButton: {
    props: ['disabled', 'loading', 'variant'],
    emits: ['click'],
    template:
      '<button :disabled="disabled || loading" @click="$emit(\'click\', $event)"><slot /></button>',
  },
  UiBadge: { template: '<span><slot /></span>' },
  UiCard: { props: ['title'], template: '<section><slot /></section>' },
  UiEmptyState: { props: ['title', 'message'], template: '<div>{{ title }} {{ message }}</div>' },
  UiInput: { props: ['modelValue', 'label'], template: '<label>{{ label }}<input /></label>' },
  UiSelect: {
    props: ['modelValue', 'label', 'options'],
    template: '<label>{{ label }}<select /></label>',
  },
  UiMoney: {
    props: ['amountCents', 'currency'],
    template: '<span>{{ amountCents }} {{ currency }}</span>',
  },
}

describe('ProductLedgerView', () => {
  beforeEach(() => {
    getProduct.mockReset()
    start.mockReset()
    setProduct.mockReset()
    stop.mockReset()
    deleteTransaction.mockReset()
    getProduct.mockReturnValue(product)
    const rows = [
      tx({ source: 'import', description: 'Imported row' }),
      tx({ source: 'manual', counterparty: 'Manual row', booked_at: '2026-01-02T00:00:00Z' }),
    ]
    filtered.value = rows
    transactions.value = rows
  })

  it('shows imported rows without regressing the ledger view and opens the import modal', async () => {
    const wrapper = mount(ProductLedgerView, { global: { stubs } })

    expect(start).toHaveBeenCalledOnce()
    expect(setProduct).toHaveBeenCalledWith('product-1')
    expect(wrapper.text()).toContain('Imported')
    expect(wrapper.text()).toContain('Manual row')

    await wrapper.get('button').trigger('click')

    expect(wrapper.get('.tx-import-stub').attributes('data-open')).toBe('true')
  })
})
