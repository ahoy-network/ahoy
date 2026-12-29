import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'

import { AuthProvider } from '@/auth/AuthProvider'
import type { Me } from '@/lib/api'
import { AppRoutes } from '@/routes'

export function makeMe(overrides: Partial<Me> = {}): Me {
  return {
    user: { id: 'u-1', email: 'ann@acme.test', name: 'Ann' },
    tenant: { id: 't-1', name: 'Acme', slug: 'acme' },
    organization_id: 'o-1',
    permissions: ['ahoy:workspace:read', 'ahoy:room:read'],
    edition: 'community',
    ...overrides,
  }
}

type Handler = (req: { method: string; path: string }) => Response | Promise<Response>

/** Replaces fetch with a router keyed by "METHOD /path". */
export function mockFetch(routes: Record<string, Handler | Response>) {
  const calls: string[] = []
  const impl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url
    const method = init?.method ?? 'GET'
    const key = `${method} ${path}`
    calls.push(key)
    const route = routes[key]
    if (!route) return json({ error: { code: 'NOT_FOUND', message: `no mock for ${key}` } }, 404)
    return typeof route === 'function' ? route({ method, path }) : route.clone()
  })
  vi.stubGlobal('fetch', impl)
  return { calls, fetch: impl }
}

export function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

export const unauthorized = () => json({ error: { code: 'AUTHORIZATION', message: 'authentication required' } }, 401)

export function renderApp(path = '/') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** Opens a Select and takes the option with that label. */
export async function choose(select: HTMLElement, label: string) {
  await userEvent.click(select)
  await userEvent.click(await screen.findByRole('option', { name: label }))
}
