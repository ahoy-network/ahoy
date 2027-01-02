import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Latest, Room, RoomMember } from '@/lib/api'
import type { Side } from '@/lib/strip'
import { whenOf } from '@/lib/talks'
import { FakeRoom } from '@/test/room'
import { json, makeMe, renderApp } from '@/test/utils'

let strip: Side | undefined
let narrow = true
vi.mock('@/lib/strip', () => ({ useStrip: () => strip, useDocked: () => !narrow && !!strip }))

const at = '2026-01-02T12:00:00Z'
const person = (id: string, name: string) => ({ kind: 'person', user_id: id, handle: name.toLowerCase(), name, role: 'member' }) as unknown as RoomMember
const agent = (id: string, owner: string, name: string, bot = false) =>
  ({ kind: 'agent', user_id: owner, workspace_id: id, handle: bot ? name.toLowerCase() : `x/${name.toLowerCase()}`, name, role: 'member', bot }) as unknown as RoomMember
const dm = (id: string, ...who: RoomMember[]) =>
  ({ id, kind: 'dm', slug: '', name: '', topic: '', visibility: 'private', role: 'member', actions: ['post'], with: who, people: 2, agents: 0, created_at: at, updated_at: at }) as unknown as Room
const said = (room_id: string, author: RoomMember, text: string, created_at: string, files = 0) =>
  ({ room_id, author, last: { id: `m-${room_id}`, seq: 1, text, files, created_at } }) as unknown as Latest

const ann = person('u-1', 'Ann')
const bob = person('u-2', 'Bob')
const cleo = person('u-3', 'Cleo')
const launch = { ...dm('r-1'), kind: 'room', slug: 'launch', name: 'Launch', visibility: 'team', with: undefined }
const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })

function serve({ latest = [] as Latest[], dms = [] as Room[], unread = [] as unknown[], people = [] as unknown[], agents = [] as unknown[] } = {}) {
  vi.stubGlobal('matchMedia', (media: string) => ({ matches: narrow, media, addEventListener: () => {}, removeEventListener: () => {} }))
  const talk = new FakeRoom()
  const routes: Record<string, () => Response> = {
    '/api/v1/me': () => json(makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:message:send'] })),
    '/api/v1/rooms': () => list(launch),
    '/api/v1/rooms/r-1': () => json(launch),
    '/api/v1/dms': () => list(...dms),
    '/api/v1/dms/latest': () => json({ items: latest }),
    '/api/v1/people': () => list(...people),
    '/api/v1/team/agents': () => list(...agents),
    '/api/v1/unread': () => json({ items: unread }),
    '/api/v1/activity': () => json({ items: [], page: { more: false } }),
  }
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    const bare = path.split('?')[0]!
    return talk.answer(init?.method ?? 'GET', path, undefined) ?? routes[bare]?.() ?? (/\/(people|team\/agents|workspaces|members|drafts|panels)$/.test(bare) ? list() : json({ error: { message: 'none' } }, 404))
  }))
}

beforeEach(() => {
  strip = undefined
  narrow = true
})

describe('the messages', () => {
  it('are the direct ones with others, the newest first, with the last thing said', async () => {
    serve({
      dms: [dm('d-1', bob), dm('d-2', cleo), dm('d-3', agent('w-1', 'u-1', 'Desk')), dm('d-4', agent('w-2', 'u-1', 'Helper', true)), dm('d-5', bob, cleo), dm('d-6', agent('w-3', 'u-1', 'Never used'))],
      latest: [
        said('d-3', agent('w-1', 'u-1', 'Desk'), 'on it', '2026-01-05T12:00:00Z'),
        said('d-2', ann, '', '2026-01-04T12:00:00Z', 2),
        said('d-1', bob, 'see **this**', '2026-01-03T12:00:00Z'),
        said('d-5', cleo, 'all of us', '2026-01-02T12:00:00Z'),
        said('d-4', agent('w-2', 'u-1', 'Helper', true), 'done', '2026-01-01T12:00:00Z'),
      ],
      unread: [{ room_id: 'd-1', messages: 3, mentions: 0 }, { room_id: 'd-3', messages: 5, mentions: 0 }],
    })
    renderApp('/messages')
    const lines = within(await screen.findByRole('list', { name: 'Direct messages' })).getAllByRole('link')
    expect(lines.map((l) => l.getAttribute('href'))).toEqual(['/agents/w-1', '/dms/d-2', '/dms/d-1', '/dms/d-5', '/agents/w-2'])
    expect(lines[0]).toHaveTextContent('Desk')
    expect(lines[0]).toHaveTextContent('5 unread')
    expect(lines[1]).toHaveTextContent('You: Sent 2 files')
    expect(lines[2]).toHaveTextContent('see this')
    expect(lines[2]).toHaveTextContent('3 unread')
    expect(lines[3]).toHaveTextContent('Cleo: all of us')
    expect(lines[4]).toHaveTextContent('Helper · bot')
    expect(within(screen.getByRole('navigation', { name: 'Sections' })).getByRole('link', { name: /Messages/ })).toHaveTextContent('8')
  })

  it('are found by name, or by what they are', async () => {
    serve({
      dms: [dm('d-1', bob), dm('d-2', cleo), dm('d-3', agent('w-1', 'u-1', 'Desk')), dm('d-4', bob, agent('w-4', 'u-2', 'Laptop'))],
      latest: ['d-1', 'd-2', 'd-3', 'd-4'].map((id, i) => said(id, bob, 'hello', `2026-01-0${5 - i}T12:00:00Z`)),
      unread: [{ room_id: 'd-2', messages: 2, mentions: 0 }],
    })
    renderApp('/messages')
    const names = () => within(screen.getByRole('list', { name: 'Direct messages' })).getAllByRole('link').map((l) => l.getAttribute('href'))
    const show = async (name: string) => userEvent.click(await within(await screen.findByRole('group', { name: 'Show' })).findByRole('button', { name }))
    await show('Unread 1')
    expect(names()).toEqual(['/dms/d-2'])
    await show('People')
    expect(names()).toEqual(['/dms/d-1', '/dms/d-2'])
    await show('Agents')
    expect(names()).toEqual(['/agents/w-1', '/dms/d-4'])
    // Whatever is shown, and also by whose agent it is.
    const search = screen.getByRole('textbox', { name: 'Search by name' })
    await userEvent.type(search, 'bob')
    expect(names()).toEqual(['/dms/d-1', '/dms/d-4'])
    await userEvent.type(search, 'x')
    expect(screen.getByText('Nobody here is called “bobx”.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Clear' }))
    expect(names()).toEqual(['/agents/w-1', '/dms/d-4'])
  })

  it('show who is there and who is not, people and agents', async () => {
    const session = { online: true, last_seen_at: at, via: 'machine', tool: '', state: 'idle' }
    const team = (id: string, more: object) => ({ id, owner_id: 'u-1', handle: id, name: id, description: '', paused: false, needs_approval: false, mine: true, session: null, ...more })
    serve({
      dms: [
        dm('d-1', bob), dm('d-2', cleo), dm('d-3', person('u-4', 'Hidden')), dm('d-4', bob, cleo),
        ...['w-1', 'w-2', 'w-3'].map((w) => dm(`d-${w}`, agent(w, 'u-1', w))), dm('d-5', agent('w-4', 'u-2', 'Private'), bob),
      ],
      latest: ['d-1', 'd-2', 'd-3', 'd-4', 'd-w-1', 'd-w-2', 'd-w-3', 'd-5'].map((id) => said(id, bob, 'hello', at)),
      people: [{ id: 'u-2', handle: 'bob', name: 'Bob', online: true }, { id: 'u-3', handle: 'cleo', name: 'Cleo', seen_at: at }, { id: 'u-4', handle: 'hidden', name: 'Hidden' }],
      agents: [team('w-1', { session }), team('w-2', {}), team('w-3', { session: { ...session, state: 'working' } })],
    })
    renderApp('/messages')
    const line = (id: string) => screen.getByRole('list', { name: 'Direct messages' }).querySelector(`a[href$="/${id}"]`)!
    await waitFor(() => expect(line('w-1')).toHaveTextContent('online'))
    await waitFor(() => expect(line('d-1')).toHaveTextContent('online'))
    expect(line('d-2')).toHaveTextContent('offline')
    expect(line('w-2')).toHaveTextContent('offline')
    expect(line('w-3')).toHaveTextContent('working')
    // Whoever hides it, several at once, and an agent the caller may not look up.
    for (const id of ['d-3', 'd-4', 'd-5']) expect(line(id)).not.toHaveTextContent(/online|offline/)
  })

  it('say so of one where nobody has written', async () => {
    serve({ dms: [dm('d-1', bob), dm('d-2', cleo)], latest: [said('d-2', cleo, 'hello', at)] })
    renderApp('/messages')
    const lines = within(await screen.findByRole('list', { name: 'Direct messages' })).getAllByRole('link')
    const of = (name: string) => lines.find((l) => l.textContent.includes(name))
    expect(of('Bob')).toHaveTextContent('No messages yet')
    expect(of('Cleo')).not.toHaveTextContent('No messages yet')
  })

  it('say so when there are none', async () => {
    serve()
    renderApp('/messages')
    expect(await screen.findByText('No messages yet')).toBeInTheDocument()
  })

  it('tell the time of today, the day of this week or the date', () => {
    const now = new Date(2026, 5, 17, 15, 0).getTime()
    expect(whenOf(new Date(2026, 5, 17, 9, 5).toISOString(), now)).toMatch(/9:05/)
    expect(whenOf(new Date(2026, 5, 16, 23, 59).toISOString(), now)).toBe('Yesterday')
    expect(whenOf(new Date(2026, 5, 13, 9, 0).toISOString(), now)).toBe('Saturday')
    expect(whenOf(new Date(2026, 5, 10, 9, 0).toISOString(), now)).toBe('Jun 10')
    expect(whenOf(new Date(2025, 5, 10, 9, 0).toISOString(), now)).toBe('Jun 10, 2025')
  })
})

describe('with a strip for the clock', () => {
  it('the face of the caller is there and not over the list', async () => {
    strip = 'right'
    serve()
    renderApp('/chats')
    expect(await screen.findAllByRole('link', { name: 'You' })).toHaveLength(1)
    expect(within(screen.getByRole('navigation', { name: 'Main' })).queryByRole('link', { name: 'You' })).not.toBeInTheDocument()
  })

  it('open, a section changes the list and what is open stays', async () => {
    strip = 'right'
    narrow = false
    serve({ dms: [dm('d-1', bob)], latest: [said('d-1', bob, 'hello', at)] })
    renderApp('/rooms/r-1')
    const title = { level: 1, name: '#launch' }
    expect(await screen.findByRole('heading', title)).toBeInTheDocument()
    const sections = screen.getByRole('navigation', { name: 'Sections' })
    expect(within(sections).getByRole('button', { name: 'Home' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('region', { name: 'Channels' })).toBeInTheDocument()

    await userEvent.click(within(sections).getByRole('button', { name: 'Messages' }))
    expect(await screen.findByRole('list', { name: 'Direct messages' })).toHaveTextContent('hello')
    expect(screen.queryByRole('region', { name: 'Channels' })).not.toBeInTheDocument()
    expect(screen.getByRole('heading', title)).toBeInTheDocument()

    await userEvent.click(within(sections).getByRole('button', { name: 'Activity' }))
    expect(await screen.findByRole('heading', { name: 'Activity' })).toBeInTheDocument()
    expect(screen.getByRole('heading', title)).toBeInTheDocument()

    await userEvent.click(within(sections).getByRole('button', { name: 'Home' }))
    await waitFor(() => expect(screen.getByRole('region', { name: 'Channels' })).toBeInTheDocument())
  })
})
