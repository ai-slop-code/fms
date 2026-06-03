import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

const login = vi.fn()
const push = vi.fn()

vi.mock('vue-router', () => ({
  useRouter: () => ({ push }),
  useRoute: () => ({ query: {} }),
}))

vi.mock('@/stores/useAuthStore', () => ({
  useAuthStore: () => ({ login }),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), info: vi.fn(), success: vi.fn(), dismiss: vi.fn() }),
}))

import LoginView from './LoginView.vue'

const stubs = { RouterLink: { template: '<a><slot /></a>' } }

describe('LoginView', () => {
  it('shows a validation message and does not call login when fields are empty', async () => {
    const wrapper = mount(LoginView, { global: { stubs } })
    await wrapper.find('form').trigger('submit.prevent')

    expect(login).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Email and password are required')
  })

  it('disables the submit button while the request is in flight', async () => {
    let resolveLogin: () => void = () => {}
    login.mockImplementation(() => new Promise<void>((r) => (resolveLogin = r)))

    const wrapper = mount(LoginView, { global: { stubs } })
    await wrapper.findAll('input')[0].setValue('a@b.c')
    await wrapper.findAll('input')[1].setValue('secret')
    await wrapper.find('form').trigger('submit.prevent')

    expect(login).toHaveBeenCalledOnce()
    expect(wrapper.find('button[type="submit"]').attributes('disabled')).toBeDefined()

    resolveLogin()
    await Promise.resolve()
  })
})
