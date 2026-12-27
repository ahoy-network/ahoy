import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { json, makeMe, mockFetch, renderApp, unauthorized } from '@/test/utils'

const admin = makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:admin:access'] })

describe('route guard', () => {
  it('shows a loading state, then redirects anonymous users to the login page', async () => {
    mockFetch({ 'GET /api/v1/me': unauthorized })
    renderApp('/rooms')
    expect(screen.getByRole('status')).toHaveTextContent('Loading')
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/login?next=%2Frooms')
    expect(screen.queryByRole('navigation', { name: 'Main' })).not.toBeInTheDocument()
  })

  it('lets a signed-in user through to the shell', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/rooms')
    expect(await screen.findByRole('heading', { name: 'Rooms' })).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: 'Main' })).toBeInTheDocument()
  })

  it('reports a server outage instead of bouncing to login, and can retry', async () => {
    let up = false
    mockFetch({
      'GET /api/v1/me': () => (up ? json(makeMe()) : json({ error: { code: 'INTERNAL', message: 'db is down' } }, 500)),
    })
    renderApp('/workspaces')
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not reach the Ahoy server')
    expect(screen.getByText('db is down')).toBeInTheDocument()
    up = true
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('heading', { name: 'Workspaces' })).toBeInTheDocument()
  })
})

describe('login page', () => {
  it('links to the BFF login, preserving a safe next', async () => {
    mockFetch({ 'GET /api/v1/me': unauthorized })
    renderApp('/login?next=/admin')
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/login?next=%2Fadmin')
  })

  it('ignores an open-redirect next', async () => {
    mockFetch({ 'GET /api/v1/me': unauthorized })
    renderApp('/login?next=//evil.test')
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/login?next=%2F')
  })

  it.each([
    ['denied', 'cancelled or refused'],
    ['expired', 'expired'],
    ['state', 'did not match'],
    ['anything-else', 'Sign-in failed'],
  ])('explains callback error %s', async (code, text) => {
    mockFetch({ 'GET /api/v1/me': unauthorized })
    renderApp(`/login?error=${code}`)
    expect(await screen.findByRole('alert')).toHaveTextContent(text)
  })

  it('sends an already signed-in user on to where they were going', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/login?next=/me')
    expect(await screen.findByRole('heading', { name: 'Me' })).toBeInTheDocument()
  })
})

describe('app shell sidebar', () => {
  it('lists the sections, and the settings behind the gear without Admin', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/team')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    expect(within(nav).getByRole('link', { name: 'Team' })).toHaveAttribute('href', '/team')
    for (const label of ['Your agents', 'Rooms', 'Direct messages']) {
      expect(within(nav).getByRole('region', { name: label })).toBeInTheDocument()
    }
    await userEvent.click(screen.getByRole('link', { name: 'Settings' }))
    const settings = await screen.findByRole('navigation', { name: 'Settings' })
    for (const label of ['Account', 'Agents', 'Inbox']) {
      expect(within(settings).getByRole('link', { name: label })).toBeInTheDocument()
    }
    expect(within(settings).queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument()
  })

  it('shows Admin with ahoy:admin:access', async () => {
    mockFetch({ 'GET /api/v1/me': json(admin) })
    renderApp('/me')
    const settings = await screen.findByRole('navigation', { name: 'Settings' })
    expect(within(settings).getByRole('link', { name: 'Admin' })).toHaveAttribute('href', '/admin')
  })

  it('navigates between sections', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('link', { name: 'Agents' }))
    expect(await screen.findByRole('heading', { name: 'Workspaces' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('link', { name: 'Find or create a room' }))
    expect(await screen.findByRole('heading', { name: 'Rooms' })).toBeInTheDocument()
  })

  it('opens on the team, or on the agents without it, and shows 404 inside the shell', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    const { unmount } = renderApp('/')
    expect(await screen.findByRole('heading', { name: 'Team' })).toBeInTheDocument()
    unmount()
    mockFetch({ 'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:workspace:read'] })) })
    const again = renderApp('/')
    expect(await screen.findByRole('heading', { name: 'Workspaces' })).toBeInTheDocument()
    again.unmount()
    renderApp('/nope')
    expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: 'Main' })).toBeInTheDocument()
  })

  it('switches the theme', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/me')
    const dark = document.documentElement.classList.contains('dark')
    await userEvent.click(await screen.findByRole('button', { name: dark ? 'Use the light theme' : 'Use the dark theme' }))
    expect(document.documentElement.classList.contains('dark')).toBe(!dark)
    expect(screen.getByRole('button', { name: dark ? 'Use the dark theme' : 'Use the light theme' })).toBeInTheDocument()
  })
})

describe('permission-gated Admin page', () => {
  it('renders for admins', async () => {
    mockFetch({ 'GET /api/v1/me': json(admin) })
    renderApp('/admin')
    expect(await screen.findByRole('heading', { name: 'Admin' })).toBeInTheDocument()
  })

  it('is refused by URL for users without the permission', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/admin')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
    expect(screen.queryByRole('heading', { name: 'Admin' })).not.toBeInTheDocument()
  })
})

describe('me page', () => {
  it('shows user, tenant and permissions', async () => {
    mockFetch({ 'GET /api/v1/me': json(admin) })
    renderApp('/me')
    expect(await screen.findByRole('heading', { name: 'Me' })).toBeInTheDocument()
    expect(screen.getByText('ann@acme.test')).toBeInTheDocument()
    expect(within(screen.getByRole('main')).getByText('Acme')).toBeInTheDocument()
    expect(screen.getByText('community')).toBeInTheDocument()
    const list = screen.getByRole('list', { name: 'Permissions' })
    expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'ahoy:workspace:read',
      'ahoy:admin:access',
    ])
  })

  it('says so when there are no permissions', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe({ permissions: [] })) })
    renderApp('/me')
    expect(await screen.findByText(/no permissions/)).toBeInTheDocument()
  })
})

describe('sign out', () => {
  it('calls the BFF and follows its redirect', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign })
    const { calls } = mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'POST /auth/logout': json({ redirect: 'https://idp.test/logout?x=1' }),
    })
    renderApp('/workspaces')
    await userEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://idp.test/logout?x=1'))
    expect(calls).toContain('POST /auth/logout')
  })
})
