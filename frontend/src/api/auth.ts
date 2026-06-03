import { api } from './http'

export interface User {
  id: number
  email: string
  role: string
  status: string
  created_at: string
}

export interface Credentials {
  email: string
  password: string
  device_uuid?: string
  device_label?: string
}

export function register(body: Credentials): Promise<{ user: User }> {
  return api('/auth/register', { method: 'POST', body: JSON.stringify(body) })
}

export function login(body: Credentials): Promise<{ user: User }> {
  return api('/auth/login', { method: 'POST', body: JSON.stringify(body) })
}

export function logout(): Promise<void> {
  return api('/auth/logout', { method: 'POST' })
}

export function me(): Promise<{ user: User }> {
  return api('/auth/me', {}, { skipUnauthorizedHandler: true })
}
