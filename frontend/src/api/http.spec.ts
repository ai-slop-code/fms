import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiRequestError, setUnauthorizedHandler } from './http'

function mockFetch(status: number, body: unknown, headers: Record<string, string> = {}) {
  const text = body === undefined ? '' : JSON.stringify(body)
  return vi.fn().mockResolvedValue(
    new Response(text, {
      status,
      headers: { 'Content-Type': 'application/json', ...headers },
    }),
  )
}

describe('api()', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    setUnauthorizedHandler(null)
  })

  it('parses a successful JSON response', async () => {
    vi.stubGlobal('fetch', mockFetch(200, { user: { id: 1 } }))
    const out = await api<{ user: { id: number } }>('/auth/me')
    expect(out.user.id).toBe(1)
  })

  it('prefixes /api and sends credentials', async () => {
    const fetchMock = mockFetch(200, {})
    vi.stubGlobal('fetch', fetchMock)
    await api('/auth/me')
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/auth/me',
      expect.objectContaining({ credentials: 'include' }),
    )
  })

  it('throws ApiRequestError from the error envelope', async () => {
    vi.stubGlobal('fetch', mockFetch(400, { error: { message: 'bad input', request_id: 'req-1' } }))
    await expect(api('/auth/login')).rejects.toMatchObject({
      message: 'bad input',
      status: 400,
      requestId: 'req-1',
    })
  })

  it('invokes the unauthorized handler on 401', async () => {
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    vi.stubGlobal('fetch', mockFetch(401, { error: { message: 'unauthorized' } }))
    await expect(api('/auth/me')).rejects.toBeInstanceOf(ApiRequestError)
    expect(handler).toHaveBeenCalledOnce()
  })

  it('does not force a json content type for FormData uploads', async () => {
    const fetchMock = mockFetch(200, {})
    vi.stubGlobal('fetch', fetchMock)
    const formData = new FormData()
    formData.append('product_uuid', 'p1')
    await api('/imports/transactions', { method: 'POST', body: formData })
    const call = vi.mocked(fetchMock).mock.calls[0]?.[1] as RequestInit
    const headers = new Headers(call.headers)
    expect(headers.get('Content-Type')).toBeNull()
  })
})
