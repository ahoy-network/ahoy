// Thin client for the Ahoy BFF. Authentication is an httpOnly session cookie
// set by the server, so there are no tokens in JavaScript: every request just
// sends cookies (same origin in dev through the Vite proxy, and in production
// through nginx).

export interface Me {
  user: { id: string; email: string; name: string }
  tenant: { id: string; name: string }
  organization_id: string
  permissions: string[]
  edition: string
}

/** Someone who signed in to the team at least once. */
export interface Person {
  id: string
  handle: string
  name: string
  email: string
  last_seen_at: string
}

export interface Paginated<T> {
  items: T[]
  page: { total: number; limit: number; offset: number }
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly requestId?: string

  constructor(status: number, code: string, message: string, requestId?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.requestId = requestId
  }
}

interface ErrorBody {
  error?: { code?: string; message?: string; request_id?: string }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: {
      Accept: 'application/json',
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) {
    let parsed: ErrorBody = {}
    try {
      parsed = (await res.json()) as ErrorBody
    } catch {
      // not JSON (e.g. a proxy error page): fall back to the status text
    }
    throw new ApiError(
      res.status,
      parsed.error?.code ?? 'UNKNOWN',
      parsed.error?.message ?? (res.statusText || `Request failed (${res.status})`),
      parsed.error?.request_id,
    )
  }
  return (await res.json()) as T
}

/** The signed-in user, or null when there is no valid session. */
export async function fetchMe(): Promise<Me | null> {
  try {
    return await request<Me>('GET', '/api/v1/me')
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return null
    throw err
  }
}

/** One page of the team directory, by handle. */
export function fetchPeople(offset = 0): Promise<Paginated<Person>> {
  return request('GET', `/api/v1/people?offset=${offset}`)
}

/** The caller's directory entry. 404 until the server has processed their sign-in. */
export function fetchMyPerson(): Promise<Person> {
  return request('GET', '/api/v1/people/me')
}

export function changeHandle(handle: string): Promise<Person> {
  return request('PATCH', '/api/v1/people/me', { handle })
}

/** Ends the session; resolves to the URL the browser must visit next. */
export async function logout(): Promise<string> {
  const out = await request<{ redirect: string }>('POST', '/auth/logout')
  return out.redirect
}

/** Where to send the browser to start the sign-in flow. */
export function loginUrl(next?: string): string {
  return `/auth/login?next=${encodeURIComponent(safeNext(next))}`
}

/** Only same-site absolute paths are accepted as a post-login destination (no open redirects). */
export function safeNext(raw: string | null | undefined): string {
  return raw && raw.startsWith('/') && !raw.startsWith('//') && !raw.startsWith('/\\') ? raw : '/'
}
