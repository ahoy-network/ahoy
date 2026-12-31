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
    expect(await screen.findByRole('heading', { name: 'Channels' })).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: 'Main' })).toBeInTheDocument()
  })

  it('reports a server outage instead of bouncing to login, and can retry', async () => {
    let up = false
    mockFetch({
      'GET /api/v1/me': () => (up ? json(makeMe()) : json({ error: { code: 'INTERNAL', message: 'db is down' } }, 500)),
    })
    renderApp('/me')
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not reach the Ahoy server')
    expect(screen.getByText('db is down')).toBeInTheDocument()
    up = true
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('heading', { name: 'Me' })).toBeInTheDocument()
  })
})

describe('login page', () => {
  it('says on an iPhone, but not in the app, to install Ahoy before signing in', async () => {
    mockFetch({ 'GET /api/v1/me': unauthorized() })
    const iPhone = { userAgent: 'iPhone', maxTouchPoints: 5 }
    vi.stubGlobal('navigator', iPhone)
    const { unmount } = renderApp('/login')
    expect(await screen.findByRole('region', { name: 'Install Ahoy' })).toHaveTextContent(/before you sign in/)
    expect(screen.getByRole('link', { name: 'Sign in' })).toBeInTheDocument()
    unmount()
    vi.stubGlobal('navigator', { ...iPhone, standalone: true })
    renderApp('/login')
    expect(await screen.findByRole('link', { name: 'Sign in' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Install Ahoy' })).not.toBeInTheDocument()
  })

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
  it('lists the sections, and the account and inbox behind the gear', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/rooms')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    expect(within(nav).getByRole('link', { name: 'Activity' })).toHaveAttribute('href', '/activity')
    for (const label of ['Your agents', 'Channels', 'Direct messages']) {
      expect(within(nav).getByRole('region', { name: label })).toBeInTheDocument()
    }
    await userEvent.click(screen.getByRole('link', { name: 'Settings' }))
    const settings = await screen.findByRole('navigation', { name: 'Settings' })
    for (const label of ['Account', 'Inbox']) {
      expect(within(settings).getByRole('link', { name: label })).toBeInTheDocument()
    }
  })

  it('navigates between sections', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('link', { name: 'Inbox' }))
    expect(await screen.findByRole('heading', { name: 'Inbox' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('link', { name: 'Find or create a channel' }))
    expect(await screen.findByRole('heading', { name: 'Channels' })).toBeInTheDocument()
  })

  it('opens on what is for the caller, or on the account without it, and shows 404 inside the shell', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    const { unmount } = renderApp('/')
    expect(await screen.findByRole('heading', { name: 'Activity' })).toBeInTheDocument()
    unmount()
    mockFetch({ 'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:workspace:read'] })) })
    const again = renderApp('/')
    expect(await screen.findByRole('heading', { name: 'Me' })).toBeInTheDocument()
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

describe('the settings of the server', () => {
  it('renders for admins', async () => {
    mockFetch({ 'GET /api/v1/me': json(admin) })
    renderApp('/admin')
    expect(await screen.findByRole('heading', { name: 'Server settings' })).toBeInTheDocument()
  })

  it('is refused by URL for users without the permission', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()) })
    renderApp('/admin')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
    expect(screen.queryByRole('heading', { name: 'Server settings' })).not.toBeInTheDocument()
  })
})

describe('me page', () => {
  it('says who the caller is and where', async () => {
    mockFetch({ 'GET /api/v1/me': json(admin) })
    renderApp('/me')
    expect(await screen.findByRole('heading', { name: 'Me' })).toBeInTheDocument()
    expect(screen.getByText('ann@acme.test')).toBeInTheDocument()
    expect(screen.getByRole('list', { name: 'Account' })).toHaveTextContent('Acme')
    expect(screen.getByText('community')).toBeInTheDocument()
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
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://idp.test/logout?x=1'))
    expect(calls).toContain('POST /auth/logout')
  })

  it('is in the page of the caller on a phone, which has no list beside it', async () => {
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: true, media, addEventListener: () => {}, removeEventListener: () => {} }))
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign })
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'POST /auth/logout': json({ redirect: 'https://idp.test/logout' }) })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://idp.test/logout'))
  })
})
