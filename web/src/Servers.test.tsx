import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'

import App from '@/App'
import { AuthProvider } from '@/auth/AuthProvider'
import { fileUrl } from '@/lib/files'
import { inviteUrl } from '@/lib/invite'
import { lastServer, rememberServer } from '@/lib/server'
import { Entrance } from '@/pages/Entrance'
import { FakeEventSource } from '@/test/eventSource'
import { json, makeMe, mockFetch, unauthorized } from '@/test/utils'

const acme = { id: 't-1', name: 'Acme', slug: 'acme' }
const labs = { id: 't-2', name: 'Labs', slug: 'labs' }
const user = makeMe().user
const notFound = () => json({ error: { code: 'NOT_FOUND', message: 'server not found' } }, 404)

afterEach(() => window.history.replaceState(null, '', '/'))

function open(path: string) {
  window.history.replaceState(null, '', path)
  render(<App />)
}

describe('a page of a server', () => {
  it('asks only about that server', async () => {
    const { calls } = mockFetch({ 'GET /api/v1/s/labs/me': json(makeMe({ tenant: labs })) })
    open('/s/labs/rooms')
    expect(await screen.findByRole('heading', { level: 1, name: 'Channels' })).toBeInTheDocument()
    await waitFor(() => expect(FakeEventSource.opened.length).toBeGreaterThan(0))
    expect(FakeEventSource.opened.map((s) => s.url)).toEqual(['/api/v1/s/labs/stream'])
    expect(calls.length).toBeGreaterThan(1)
    expect(calls.filter((c) => !c.includes(' /api/v1/s/labs/'))).toEqual([
      'GET /api/v1/account',
      'GET /api/v1/account/invitations',
    ])
    expect(screen.getByRole('link', { name: 'Activity' })).toHaveAttribute('href', '/s/labs/activity')
    expect(fileUrl('f-1')).toBe('/api/v1/s/labs/files/f-1/content')
    expect(inviteUrl({ kind: 'link', token: 'x' })).toBe(`${window.location.origin}/s/labs/invite#link=x`)
    expect(lastServer()).toBe('labs')
  })

  it('comes back to the same place after signing in', async () => {
    mockFetch({ 'GET /api/v1/s/labs/me': unauthorized })
    open('/s/labs/rooms/r-1')
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute(
      'href',
      '/auth/login?next=%2Fs%2Flabs%2Frooms%2Fr-1',
    )
  })

  it('tells someone who is not in it, and offers the ones they are in', async () => {
    mockFetch({ 'GET /api/v1/s/labs/me': notFound, 'GET /api/v1/account': json({ user, teams: [acme] }) })
    open('/s/labs')
    expect(await screen.findByText('You are not in this server')).toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'Go to Acme' })).toHaveAttribute('href', '/s/acme')
    expect(FakeEventSource.opened).toEqual([])
  })

  it('lets someone with an account accept an invitation to another server', async () => {
    mockFetch({
      'GET /api/v1/s/labs/me': notFound,
      'POST /auth/invitation/preview': json({
        team: 'Labs',
        email: 'a***@acme.test',
        expires_at: '',
        password_required: false,
      }),
    })
    open('/s/labs/invite#email=tok')
    expect(await screen.findByRole('button', { name: 'Join the server' })).toBeInTheDocument()
    expect(screen.getByText(/You keep the account you already have/)).toBeInTheDocument()
  })
})

describe('an address of no server', () => {
  function enter(path: string, teams = [acme, labs]) {
    mockFetch({ 'GET /api/v1/me': json(makeMe({ tenant: acme })), 'GET /api/v1/account': json({ user, teams }) })
    return renderEntrance(path)
  }
  function renderEntrance(path: string) {
    const go = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={[path]}>
          <AuthProvider>
            <Entrance go={go} />
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    return go
  }

  it('goes to the last server, while the person is in it', async () => {
    rememberServer('labs')
    const go = enter('/')
    await waitFor(() => expect(go).toHaveBeenLastCalledWith('/s/labs'))
  })

  it('goes to the first one otherwise', async () => {
    rememberServer('gone')
    const go = enter('/')
    await waitFor(() => expect(go).toHaveBeenLastCalledWith('/s/acme'))
  })

  it('keeps an old address, in the server they signed in to', async () => {
    rememberServer('labs')
    const go = enter('/rooms/r-1?at=3', [labs, acme])
    await waitFor(() => expect(go).toHaveBeenLastCalledWith('/s/acme/rooms/r-1?at=3'))
  })

  it('asks to sign in', async () => {
    mockFetch({ 'GET /api/v1/me': unauthorized, 'GET /api/v1/account': unauthorized })
    renderEntrance('/rooms/r-1')
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute(
      'href',
      '/auth/login?next=%2Frooms%2Fr-1',
    )
  })

  it('says so when they are in none', async () => {
    const go = enter('/', [])
    expect(await screen.findByText('You are not in this server')).toBeInTheDocument()
    expect(go).not.toHaveBeenCalled()
  })
})
