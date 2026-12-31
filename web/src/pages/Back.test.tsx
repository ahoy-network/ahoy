import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { AuthProvider } from '@/auth/AuthProvider'
import { MovingRouter } from '@/components/MovingRouter'
import { AppRoutes } from '@/routes'
import { FakeRoom } from '@/test/room'
import { json, makeMe } from '@/test/utils'

const at = '2026-01-02T12:00:00Z'
const launch = {
  id: 'r-1', kind: 'room', slug: 'launch', name: 'Launch', topic: '', visibility: 'team', join_policy: 'open', wake_mode: 'mention',
  context_requires_approval: false, default: false, agents_paused: false, role: 'member', actions: ['post'], people: 1, agents: 0,
  created_at: at, updated_at: at,
}
const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })

const here = () => window.location.pathname + window.location.search
const tap = async (name: string, within_?: string) =>
  userEvent.click(await (within_ ? within(await screen.findByRole('navigation', { name: within_ })) : screen).findByRole('link', { name }))
const reach = (address: string) => waitFor(() => expect(here()).toBe(address))
/** The finger from the side of the phone. */
const swipeBack = () => act(() => window.history.back())

function open(narrow: boolean, at = '/chats') {
  vi.stubGlobal('matchMedia', (media: string) => ({ matches: narrow, media, addEventListener: () => {}, removeEventListener: () => {} }))
  const talk = new FakeRoom()
  const routes: Record<string, () => Response> = {
    'GET /api/v1/me': () => json(makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:message:send'] })),
    'GET /api/v1/rooms/r-1': () => json(launch),
    'GET /api/v1/rooms': () => list(launch),
    'GET /api/v1/unread': () => json({ items: [] }),
    'GET /api/v1/rooms/r-1/context': () => json({ sections: [], can_edit: false }),
    'GET /api/v1/me/profile': () => json({ error: { message: 'none' } }, 404),
    'GET /api/v1/rooms/r-1/panels': () => json({ items: [] }),
  }
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
    return talk.answer(method, path, body) ?? routes[`${method} ${path.split('?')[0]}`]?.() ?? (/\/(people|team\/agents|workspaces|dms|members)$/.test(path.split('?')[0]!) ? list() : json({ error: { message: `no mock for ${path}` } }, 404))
  }))
  // The page under the first one is not of Ahoy.
  window.history.pushState(null, '', at)
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MovingRouter basename="/">
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </MovingRouter>
    </QueryClientProvider>,
  )
}

describe('the way back on a phone', () => {
  it('leaves a channel, whatever view of it is open', async () => {
    open(true)
    await tap('launch')
    await reach('/rooms/r-1')
    await tap('Settings', 'Channel')
    await reach('/rooms/r-1/settings')
    await tap('Context', 'Channel')
    await reach('/rooms/r-1/context')
    swipeBack()
    await reach('/chats')
  })

  const under = () => (window.history.state as { idx: number }).idx

  it('has nothing to go back to from any section', async () => {
    open(true)
    const first = window.history.length
    for (const [name, address] of [['Activity', '/activity'], ['Messages', '/messages']] as const) {
      await tap(name, 'Sections')
      await reach(address)
      expect(under()).toBe(0)
    }
    await tap('Home', 'Sections')
    await reach('/chats')
    expect(under()).toBe(0)
    expect(window.history.length).toBe(first)
  })

  it('finds each section as it was left, and its list when pressed again', async () => {
    open(true)
    await tap('Find or create a channel')
    await reach('/rooms')
    await tap('Activity', 'Sections')
    await reach('/activity')
    expect(under()).toBe(0)
    await tap('Home', 'Sections')
    await reach('/rooms')
    expect(under()).toBe(1)
    expect(within(screen.getByRole('navigation', { name: 'Sections' })).getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
    await tap('Home', 'Sections')
    await reach('/chats')
    expect(under()).toBe(0)
    // It was left with its list.
    await tap('Activity', 'Sections')
    await reach('/activity')
    await tap('Home', 'Sections')
    await reach('/chats')
    // What came back has its list under it.
    await tap('Find or create a channel')
    await reach('/rooms')
    await tap('Messages', 'Sections')
    await reach('/messages')
    await tap('Home', 'Sections')
    await reach('/rooms')
    swipeBack()
    await reach('/chats')
    expect(await screen.findByRole('region', { name: 'Channels' })).toBeInTheDocument()
  })

  it('leaves what is of the caller for the section where they were, whatever view of it is open', async () => {
    open(true)
    await tap('You')
    await reach('/me')
    expect(under()).toBe(1)
    await tap('Connections', 'Settings')
    await reach('/connections')
    expect(under()).toBe(1)
    await tap('Back')
    await reach('/chats')
    expect(under()).toBe(0)
  })

  it('goes back to the section that a screen was opened from, and leaves what is over it for another', async () => {
    open(true)
    await tap('Find or create a channel')
    await reach('/rooms')
    expect(under()).toBe(1)
    swipeBack()
    await reach('/chats')
    await tap('Find or create a channel')
    await reach('/rooms')
    // Twice, before the first is there.
    const activity = within(screen.getByRole('navigation', { name: 'Sections' })).getByRole('link', { name: 'Activity' })
    fireEvent.click(activity)
    fireEvent.click(activity)
    await reach('/activity')
    expect(under()).toBe(0)
    expect(await screen.findByRole('heading', { name: 'Activity' })).toBeInTheDocument()
  })

  it('with the arrow leaves all that is over the list, and nothing is left under it', async () => {
    open(true)
    const first = window.history.length
    await tap('launch')
    await tap('Details')
    await reach('/rooms/r-1?details')
    expect(window.history.length).toBe(first + 2)
    await tap('Back to home')
    await reach('/chats')
    await tap('Activity', 'Sections')
    await reach('/activity')
    expect(under()).toBe(0)
  })

  it('goes through the views on a wider screen, as in any page', async () => {
    open(false)
    await tap('launch')
    await reach('/rooms/r-1')
    await tap('Settings', 'Channel')
    await reach('/rooms/r-1/settings')
    swipeBack()
    await reach('/rooms/r-1')
  })

  it('has the finger go to the list when a notification opened it and nothing is under', async () => {
    vi.spyOn(window.history, 'length', 'get').mockReturnValue(1)
    open(true, '/rooms/r-1?details')
    await screen.findByRole('navigation', { name: 'Channel' })
    const drag = (from: number, to: number) => {
      const touch = (x: number) => ({ touches: [{ clientX: x, clientY: 300 }], changedTouches: [{ clientX: x, clientY: 300 }] })
      fireEvent.touchStart(document.body, touch(from))
      fireEvent.touchMove(document.body, touch(to))
      fireEvent.touchEnd(document.body, touch(to))
    }
    drag(200, 380) // not from the side
    expect(here()).toBe('/rooms/r-1?details')
    drag(5, 200)
    await reach('/rooms/r-1')
    drag(5, 200)
    await reach('/chats')
  })

  it('leaves the finger to the phone when there is something under', async () => {
    open(true)
    await tap('launch')
    await reach('/rooms/r-1')
    fireEvent.touchStart(document.body, { touches: [{ clientX: 5, clientY: 300 }] })
    fireEvent.touchEnd(document.body, { changedTouches: [{ clientX: 250, clientY: 300 }] })
    expect(here()).toBe('/rooms/r-1')
  })
})
