import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import UiMoney from './UiMoney.vue'

describe('UiMoney', () => {
  it('formats cents as a currency amount', () => {
    const wrapper = mount(UiMoney, { props: { amountCents: 123456, currency: 'EUR' } })
    expect(wrapper.text()).toContain('1,234.56')
  })

  it('shows an explicit sign when signed', () => {
    const wrapper = mount(UiMoney, { props: { amountCents: 5000, currency: 'EUR', signed: true } })
    expect(wrapper.text()).toContain('+')
  })

  it('colours negative amounts when colored', () => {
    const wrapper = mount(UiMoney, {
      props: { amountCents: -5000, currency: 'EUR', colored: true },
    })
    expect(wrapper.classes()).toContain('ui-money--negative')
  })

  it('stays neutral when not colored', () => {
    const wrapper = mount(UiMoney, { props: { amountCents: -5000, currency: 'EUR' } })
    expect(wrapper.classes()).toContain('ui-money--neutral')
  })
})
