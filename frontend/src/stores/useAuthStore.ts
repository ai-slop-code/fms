import { defineStore } from 'pinia'
import { ref } from 'vue'
import {
  login as apiLogin,
  logout as apiLogout,
  me as apiMe,
  register as apiRegister,
} from '@/api/auth'
import type { Credentials, User } from '@/api/auth'
import { ApiRequestError } from '@/api/http'
import { metaRepo } from '@/db/meta'

export type AuthStatus = 'unknown' | 'authenticated' | 'anonymous'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  const status = ref<AuthStatus>('unknown')

  async function withDevice(creds: Credentials): Promise<Credentials> {
    return { ...creds, device_uuid: await metaRepo.deviceUUID() }
  }

  async function login(creds: Credentials): Promise<void> {
    const { user: u } = await apiLogin(await withDevice(creds))
    user.value = u
    status.value = 'authenticated'
    await metaRepo.setCachedUser(u)
  }

  async function register(creds: Credentials): Promise<void> {
    await apiRegister(await withDevice(creds))
    await login(creds)
  }

  async function logout(): Promise<void> {
    try {
      await apiLogout()
    } finally {
      clear()
    }
  }

  async function fetchMe(): Promise<void> {
    try {
      const { user: u } = await apiMe()
      user.value = u
      status.value = 'authenticated'
      await metaRepo.setCachedUser(u)
    } catch (e) {
      // A transport failure (status 0) means we are offline, not signed out:
      // restore the last known session so the shell still renders from the
      // local cache (offline-first, spec §9). A real 401 falls through to clear.
      if (e instanceof ApiRequestError && e.status === 0) {
        const cached = await metaRepo.cachedUser()
        if (cached) {
          user.value = cached
          status.value = 'authenticated'
          return
        }
      }
      clear()
    }
  }

  function clear(): void {
    user.value = null
    status.value = 'anonymous'
    void metaRepo.clearCachedUser()
  }

  return { user, status, login, register, logout, fetchMe, clear }
})
