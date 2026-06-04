export interface ApiError {
  message: string
  requestId?: string
  status: number
}

/** Thrown by api() for any non-2xx response or transport failure. */
export class ApiRequestError extends Error implements ApiError {
  readonly requestId?: string
  readonly status: number

  constructor(message: string, status: number, requestId?: string) {
    super(message)
    this.name = 'ApiRequestError'
    this.status = status
    this.requestId = requestId
  }
}

/** Optional hook invoked on a 401 so the auth store can clear + redirect. */
type UnauthorizedHandler = () => void
let onUnauthorized: UnauthorizedHandler | null = null

export function setUnauthorizedHandler(handler: UnauthorizedHandler | null): void {
  onUnauthorized = handler
}

interface ErrorEnvelope {
  error?: { message?: string; request_id?: string }
}

export interface ApiConfig {
  /** When true, a 401 does not invoke the global unauthorized handler. */
  skipUnauthorizedHandler?: boolean
}

/**
 * api is the single network entry point (house rule §3.3). It prefixes /api,
 * sends the session cookie, parses the {error:{message,request_id}} envelope
 * into an ApiRequestError, and routes 401s through the unauthorized handler.
 */
export async function api<T>(
  path: string,
  opts: RequestInit = {},
  config: ApiConfig = {},
): Promise<T> {
  const headers = new Headers(opts.headers)
  if (opts.body !== undefined && !(opts.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  headers.set('Accept', 'application/json')

  let res: Response
  try {
    res = await fetch(`/api${path}`, {
      ...opts,
      headers,
      credentials: 'include',
    })
  } catch (e) {
    throw new ApiRequestError(e instanceof Error ? e.message : 'network error', 0)
  }

  if (res.status === 401 && !config.skipUnauthorizedHandler) {
    onUnauthorized?.()
  }

  if (res.status === 204 || res.headers.get('Content-Length') === '0') {
    if (!res.ok) {
      throw new ApiRequestError('request failed', res.status)
    }
    return undefined as T
  }

  let parsed: unknown = null
  const text = await res.text()
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = null
    }
  }

  if (!res.ok) {
    const env = parsed as ErrorEnvelope | null
    const message = env?.error?.message ?? `request failed (${res.status})`
    throw new ApiRequestError(message, res.status, env?.error?.request_id)
  }

  return parsed as T
}
