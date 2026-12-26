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
  it('lists the placeholders and hides Admin without the permission', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/workspaces')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    for (const label of ['Workspaces', 'Rooms', 'DMs']) {
      expect(within(nav).getByRole('link', { name: label })).toBeInTheDocument()
    }
    expect(within(nav).queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument()
  })

  it('shows Admin with ahoy:admin:access', async () => {
    mockFetch({ 'GET /api/v1/me': json(admin) })
    renderApp('/workspaces')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    expect(within(nav).getByRole('link', { name: 'Admin' })).toHaveAttribute('href', '/admin')
  })

  it('navigates between sections', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/workspaces')
    await userEvent.click(await screen.findByRole('link', { name: 'DMs' }))
    expect(await screen.findByRole('heading', { name: 'DMs' })).toBeInTheDocument()
  })

  it('redirects / to Workspaces and shows 404 inside the shell', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    const { unmount } = renderApp('/')
    expect(await screen.findByRole('heading', { name: 'Workspaces' })).toBeInTheDocument()
    unmount()
    renderApp('/nope')
    expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: 'Main' })).toBeInTheDocument()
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
    expect(screen.getByText('Acme')).toBeInTheDocument()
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
