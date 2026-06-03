import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/auth', () => ({
  login: vi.fn(),
  register: vi.fn(),
  logout: vi.fn(),
  me: vi.fn(),
}))

vi.mock('@/db/meta', () => ({
  metaRepo: {
    deviceUUID: vi.fn().mockResolvedValue('device-123'),
    setCachedUser: vi.fn().mockResolvedValue(undefined),
    cachedUser: vi.fn().mockResolvedValue(null),
    clearCachedUser: vi.fn().mockResolvedValue(undefined),
  },
}))

import { login as apiLogin, me as apiMe } from '@/api/auth'
import { ApiRequestError } from '@/api/http'
import { metaRepo } from '@/db/meta'
import { useAuthStore } from './useAuthStore'

describe('useAuthStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('sets the user on a successful login', async () => {
    vi.mocked(apiLogin).mockResolvedValue({
      user: { id: 1, email: 'a@b.c', role: 'user', status: 'active', created_at: 'now' },
    })
    const store = useAuthStore()
    await store.login({ email: 'a@b.c', password: 'secret' })

    expect(store.status).toBe('authenticated')
    expect(store.user?.email).toBe('a@b.c')
    expect(vi.mocked(apiLogin)).toHaveBeenCalledWith(
      expect.objectContaining({ device_uuid: 'device-123' }),
    )
  })

  it('surfaces the error when login fails', async () => {
    vi.mocked(apiLogin).mockRejectedValue(new Error('invalid email or password'))
    const store = useAuthStore()

    await expect(store.login({ email: 'a@b.c', password: 'wrong' })).rejects.toThrow(
      'invalid email or password',
    )
    expect(store.status).toBe('unknown')
    expect(store.user).toBeNull()
  })

  it('clears state when fetchMe is unauthorized', async () => {
    vi.mocked(apiMe).mockRejectedValue(new ApiRequestError('unauthorized', 401))
    const store = useAuthStore()
    await store.fetchMe()

    expect(store.status).toBe('anonymous')
    expect(store.user).toBeNull()
  })

  it('restores the cached session when fetchMe fails offline', async () => {
    vi.mocked(apiMe).mockRejectedValue(new ApiRequestError('network error', 0))
    vi.mocked(metaRepo.cachedUser).mockResolvedValueOnce({
      id: 1,
      email: 'a@b.c',
      role: 'user',
      status: 'active',
      created_at: 'now',
    })
    const store = useAuthStore()
    await store.fetchMe()

    expect(store.status).toBe('authenticated')
    expect(store.user?.email).toBe('a@b.c')
  })
})
