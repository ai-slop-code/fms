import { ref } from 'vue'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const banks = ref([{ code: 'slsp', name: 'SLSP', country: 'SK' }])
const createProduct = vi.fn().mockResolvedValue('mortgage-1')
const updateProduct = vi.fn()
const setTerm = vi.fn().mockResolvedValue('term-1')
const addRefix = vi.fn().mockResolvedValue('refix-1')
const createSavingsProductWithGoal = vi.fn().mockResolvedValue('savings-1')

vi.mock('pinia', () => ({
  storeToRefs: () => ({ banks }),
}))

vi.mock('@/stores/useProductsStore', () => ({
  useProductsStore: () => ({ createProduct, updateProduct }),
}))

vi.mock('@/stores/useLoansStore', () => ({
  useLoansStore: () => ({ setTerm, addRefix }),
}))

vi.mock('@/stores/useSavingsStore', () => ({
  useSavingsStore: () => ({ createSavingsProductWithGoal }),
}))

import ProductFormModal from './ProductFormModal.vue'

function input(wrapper: VueWrapper, label: string): HTMLInputElement {
  const field = wrapper
    .findAll('label')
    .find((node) => node.text().includes(label))
    ?.find('input')
  if (!field?.exists()) {
    throw new Error(`missing input ${label}`)
  }
  return field.element
}

async function setInput(wrapper: VueWrapper, label: string, value: string): Promise<void> {
  const field = wrapper
    .findAll('label')
    .find((node) => node.text().includes(label))
    ?.find('input')
  if (!field?.exists()) {
    throw new Error(`missing input ${label}`)
  }
  ;(field.element as HTMLInputElement).value = value
  await field.trigger('input')
}

describe('ProductFormModal', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    createProduct.mockClear()
    updateProduct.mockClear()
    setTerm.mockClear()
    addRefix.mockClear()
    createSavingsProductWithGoal.mockClear()
  })

  it('creates a mortgage with a free-text bank, term and first fix period', async () => {
    const wrapper = mount(ProductFormModal, {
      props: { open: true },
      attachTo: document.body,
      global: { stubs: { teleport: true } },
    })

    await wrapper.find('select').setValue('mortgage')
    await setInput(wrapper, 'Name', 'Home')
    await setInput(wrapper, 'Bank name', 'Community Mortgage Bank')
    await setInput(wrapper, 'Principal', '250000')
    await setInput(wrapper, 'Annual rate %', '3.75')
    await setInput(wrapper, 'Term (months)', '360')
    await setInput(wrapper, 'Start date', '2026-07-01')
    await setInput(wrapper, 'Fix until', '2031-07-01')
    await setInput(wrapper, 'Payment day', '15')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).not.toContain('Opening balance')
    expect(input(wrapper, 'Bank name').value).toBe('Community Mortgage Bank')
    expect(createProduct).toHaveBeenCalledWith({
      kind: 'mortgage',
      name: 'Home',
      bank_code: 'Community Mortgage Bank',
      currency: 'EUR',
      iban: null,
      opening_balance_cents: 0,
      credit_limit_cents: null,
      statement_day: null,
      due_day: null,
    })
    expect(setTerm).toHaveBeenCalledWith({
      product_uuid: 'mortgage-1',
      principal_cents: 25000000,
      annual_rate_bps: null,
      term_months: 360,
      start_date: '2026-07-01',
      amortization: 'annuity',
      payment_day: 15,
    })
    expect(addRefix).toHaveBeenCalledWith({
      product_uuid: 'mortgage-1',
      from_date: '2026-07-01',
      to_date: '2031-07-01',
      annual_rate_bps: 375,
    })
  })

  it('creates a savings product with a goal and first planning expense', async () => {
    const wrapper = mount(ProductFormModal, {
      props: { open: true },
      attachTo: document.body,
      global: { stubs: { teleport: true } },
    })

    await wrapper.find('select').setValue('savings')
    await wrapper.findAll('select')[1].setValue('slsp')
    await setInput(wrapper, 'Name', 'Flat buffer')
    await setInput(wrapper, 'Opening balance', '500')
    await setInput(wrapper, 'Buffer months', '6')
    await setInput(wrapper, 'Target horizon months', '12')
    await setInput(wrapper, 'First monthly expense label', 'Mortgage')
    await setInput(wrapper, 'First monthly expense amount', '1000')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(createProduct).not.toHaveBeenCalled()
    expect(createSavingsProductWithGoal).toHaveBeenCalledWith({
      product: {
        kind: 'savings',
        name: 'Flat buffer',
        bank_code: 'slsp',
        currency: 'EUR',
        iban: null,
        opening_balance_cents: 50000,
        credit_limit_cents: null,
        statement_day: null,
        due_day: null,
      },
      goal: {
        name: 'Flat buffer',
        buffer_months: 6,
        target_date: null,
        target_horizon_months: 12,
      },
      expenses: [{ label: 'Mortgage', amount_cents: 100000 }],
    })
  })
})
