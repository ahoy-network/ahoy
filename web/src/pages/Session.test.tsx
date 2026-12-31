import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Paginated, Room, RoomMember, TeamAgent } from '@/lib/api'
import type { SessionEntry } from '@/lib/session'
import { FakeEventSource } from '@/test/eventSource'
import { FakeRoom } from '@/test/room'
import { json, makeMe, renderApp } from '@/test/utils'

const then = '2026-01-02T12:00:00Z'
const desk: RoomMember = {
  id: 'm-2',
  kind: 'agent',
  user_id: 'u-1',
  workspace_id: 'w-1',
  handle: 'ann/desk',
  name: 'Desk',
  role: 'member',
  effective_role: 'member',
  joined_at: then,
}
const dm: Room = {
  id: 'r-1',
  kind: 'dm',
  slug: '',
  name: '',
  topic: '',
  visibility: 'private',
  join_policy: 'invite',
  wake_mode: 'mention',
  context_requires_approval: false,
  default: false,
  agents_paused: false,
  role: 'member',
  actions: ['post'],
  people: 1,
  agents: 1,
  with: [desk],
  created_at: then,
  updated_at: then,
}
const session = { online: true, state: 'working', last_seen_at: then, via: 'machine', tool: 'rness' } as const

function list<T>(...items: T[]): Response {
  return json({ items, page: { total: items.length, limit: 200, offset: 0 } } satisfies Paginated<T>)
}

/** The caller with one agent, and its direct message. */
function serve(over: Partial<TeamAgent> = {}) {
  const talk = new FakeRoom()
  const agent: TeamAgent = {
    id: 'w-1',
    owner_id: 'u-1',
    handle: 'desk',
    name: 'Desk',
    description: '',
    paused: false,
    needs_approval: false,
    mine: true,
    show_session: true,
    session,
    ...over,
  }
  const routes: Record<string, () => Response> = {
    'GET /api/v1/me': () =>
      json(makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:room:write', 'ahoy:message:send'] })),
    'GET /api/v1/rooms/r-1': () => json(dm),
    'POST /api/v1/dms': () => json(dm, 201),
    'GET /api/v1/dms': () => list(dm),
    'GET /api/v1/unread': () => json({ items: [] }),
    'GET /api/v1/team/agents': () => list(agent),
    'GET /api/v1/workspaces/w-1': () => json({ ...agent, visibility: 'team', wake_policy: 'everyone', created_at: '2026-01-01T00:00:00Z' }),
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
      return talk.answer(method, path, body) ?? routes[`${method} ${path.split('?')[0]}`]?.() ?? list()
    }),
  )
  return talk
}

const looks = () => FakeEventSource.opened.filter((s) => s.url.startsWith('/api/v1/workspaces/'))
const entry = (id: string, over: Partial<SessionEntry>): SessionEntry => ({ id, kind: 'answer', at: then, ...over })

/** The machine sends something to the last one looking. */
async function send(update: object) {
  await waitFor(() => expect(looks()).not.toHaveLength(0))
  act(() => looks().at(-1)!.say('session', { view: 'v', status: 'shown', doing: { what: '' }, ...update }))
}
const messages = () => screen.getByRole('list', { name: 'Messages' })

describe('the session of an agent of mine', () => {
  it('shows what happened in its program, with what was said through Ahoy', async () => {
    const talk = serve()
    talk.say('from Ahoy', {
      author: { kind: 'person', user_id: 'u-1', handle: 'ann', name: 'Ann' },
      created_at: '2026-01-02T12:05:00Z',
    })
    renderApp('/agents/w-1')
    expect(await screen.findByText('Asking your machine for the session…')).toBeInTheDocument()
    expect(screen.queryByText('Nobody has said anything yet.')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Session' })).toBeInTheDocument()

    await send({
      reset: true,
      title: 'Fix the login',
      entries: [
        entry('1', { kind: 'said', text: 'Run the *tests*' }),
        entry('2', { text: 'On **it** <img src=x> ![pic](https://x.test/p.png)' }),
        entry('3', { kind: 'tool', tool: 'Bash', text: 'Run the tests', state: 'failed', ms: 1200 }),
        entry('4', { kind: 'tool', tool: 'mcp__ahoy__inbox', state: 'done' }),
        entry('5', { kind: 'end', state: 'done', ms: 65_000 }),
        entry('6', { kind: 'woken', at: '2026-01-02T12:06:00Z' }),
      ],
    })
    expect(await screen.findByText(/Session “Fix the login” on your machine/)).toHaveTextContent('Only you see it.')
    expect(screen.getByText('Run the', { exact: false, selector: 'p' }).closest('li')).toHaveTextContent('You')
    expect(screen.getByText('tests').tagName).toBe('EM')
    expect(screen.getByText('it').tagName).toBe('STRONG')
    expect(messages().querySelector('img')).toBeNull()
    expect(screen.getByRole('link', { name: 'pic' })).toHaveAttribute('href', 'https://x.test/p.png')
    expect(screen.getByText('Finished · 1 min')).toBeInTheDocument()
    expect(messages()).toHaveTextContent(/Finished.*from Ahoy.*Woken by a message in Ahoy/)
    expect(screen.getByText('from Ahoy').closest('li')).toHaveTextContent('via Ahoy')

    // Closed, the group shows what failed.
    const group = screen.getByRole('button', { name: /Used 2 tools · 1 failed/ })
    expect(screen.getByText('Bash')).toBeInTheDocument()
    expect(screen.queryByText('ahoy · inbox')).not.toBeInTheDocument()
    await userEvent.click(group)
    expect(screen.getByText('ahoy · inbox')).toBeInTheDocument()
  })

  it('goes on as the agent works', async () => {
    serve()
    renderApp('/agents/w-1')
    await screen.findByText('Asking your machine for the session…')
    await send({ reset: true, entries: [entry('1', { kind: 'said', text: 'go' })], doing: { what: 'thinking' } })
    expect(await screen.findByText('Thinking')).toBeInTheDocument()
    await send({ doing: { what: 'writing', text: 'I am wri' } })
    expect(await screen.findByText('I am wri')).toBeInTheDocument()
    await send({
      entries: [
        entry('2', { text: 'I am writing' }),
        entry('3', { kind: 'tool', tool: 'Bash', text: 'Run it', state: 'running' }),
      ],
    })
    expect(await screen.findByText('I am writing')).toBeInTheDocument()
    expect(screen.queryByText('I am wri')).not.toBeInTheDocument()
    expect(screen.getByText('Bash: Run it')).toBeInTheDocument()
    expect(within(messages()).getByLabelText('Running')).toBeInTheDocument()
    await send({ entries: [entry('3', { kind: 'tool', tool: 'Bash', text: 'Run it', state: 'done' })] })
    expect(await within(messages()).findByLabelText('Done')).toBeInTheDocument()
    expect(within(messages()).queryByLabelText('Running')).not.toBeInTheDocument()
  })

  it('says that it needs its owner', async () => {
    serve({ session: { ...session, state: 'waiting' } })
    renderApp('/agents/w-1')
    await screen.findByText('Asking your machine for the session…')
    await send({ reset: true, entries: [entry('1', { kind: 'tool', tool: 'Bash', text: 'Delete it', state: 'running' })] })
    expect(await screen.findByText('Needs you · Bash: Delete it')).toBeInTheDocument()
    expect(screen.getByText('Answer it in rness')).toBeInTheDocument()
  })

  it('loads what came before', async () => {
    serve()
    renderApp('/agents/w-1')
    await screen.findByText('Asking your machine for the session…')
    await send({ reset: true, more: true, entries: [entry('2', { text: 'later' })] })
    await userEvent.click(await screen.findByRole('button', { name: 'Load earlier' }))
    expect(looks().at(-1)!.url).toBe('/api/v1/workspaces/w-1/session?entries=300')
    expect(looks().at(-2)!.readyState).toBe(FakeEventSource.CLOSED)
    expect(screen.getByText('later')).toBeInTheDocument() // meanwhile
    await send({ reset: true, entries: [entry('1', { text: 'sooner' }), entry('2', { text: 'later' })] })
    expect(await screen.findByText('sooner')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Load earlier' })).not.toBeInTheDocument()
  })

  it('loads older messages of Ahoy when the session is all there', async () => {
    const talk = serve()
    for (let i = 1; i <= 60; i++) talk.say(`message ${i}`, { created_at: '2026-01-02T11:00:00Z' })
    renderApp('/agents/w-1')
    await send({ reset: true, entries: [entry('1', { text: 'hello' })] })
    await screen.findByText('hello')
    expect(screen.queryByText('message 1')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Load earlier' }))
    expect(await screen.findByText('message 1')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Load earlier' })).not.toBeInTheDocument()
  })

  it.each([
    ['off', 'That machine does not show its sessions'],
    ['unsupported', 'Its session can’t be seen from here yet'],
    ['unreadable', 'Its session could not be read'],
  ])('says why it does not show: %s', async (status, text) => {
    serve()
    renderApp('/agents/w-1')
    await screen.findByText('Asking your machine for the session…')
    await send({ reset: true, status })
    expect(await screen.findByText(text)).toBeInTheDocument()
  })

  it.each<[string, Partial<TeamAgent>, string]>([
    ['with a key', { session: { ...session, via: 'key' } }, 'Its session can’t be seen from here'],
    ['turned off', { show_session: false }, 'Its session is turned off'],
  ])('asks for nothing when there is none to see: %s', async (_, over, text) => {
    serve(over)
    renderApp('/agents/w-1')
    expect(await screen.findByText(text)).toBeInTheDocument()
    expect(looks()).toHaveLength(0)
    expect(screen.queryByText('Nobody has said anything yet.')).not.toBeInTheDocument()
  })

  it.each<[string, TeamAgent['session'], string, string]>([
    ['on', { ...session, state: 'idle', via: 'key' }, 'It answers by itself.', 'Free · rness'],
    ['off', { ...session, online: false, via: 'key' }, 'Offline. It will get this when it is back.', 'Offline ·'],
  ])('says of a bot only whether it answers: %s', async (_, now, hint, status) => {
    serve({ bot: true, session: now })
    renderApp('/agents/w-1')
    expect(await screen.findByText(hint)).toBeInTheDocument()
    expect(screen.getByText((text) => text.startsWith(status))).toBeInTheDocument()
    expect(screen.queryByText(/session can’t be seen/)).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Connect Desk' })).not.toBeInTheDocument()
  })

  it.each<[string, Partial<TeamAgent>]>([
    ['offline', { session: { ...session, online: false } }],
    ['never connected', { session: null }],
  ])('tells how to connect it: %s', async (_, over) => {
    serve(over)
    renderApp('/agents/w-1')
    const connect = await screen.findByRole('region', { name: 'Connect Desk' })
    expect(connect).toHaveTextContent(`Read ${window.location.origin}/connect.md and connect me to Ahoy as desk`)
    expect(screen.getByText('Offline. It will get this when you connect it.')).toBeInTheDocument()
    expect(looks()).toHaveLength(0)
    await userEvent.click(within(connect).getByRole('button', { name: 'Other ways' }))
    expect(screen.getByRole('dialog', { name: 'Connect Desk' })).toBeInTheDocument()
  })

  it('comes at once with what was said through Ahoy, unless the machine takes long', async () => {
    const talk = serve()
    talk.say('from Ahoy')
    renderApp('/agents/w-1')
    await screen.findByText('Asking your machine for the session…')
    await waitFor(() => expect(talk.requests.length).toBeGreaterThan(0))
    await act(() => new Promise((done) => setTimeout(done, 100)))
    expect(screen.queryByText('from Ahoy')).not.toBeInTheDocument()
    expect(await screen.findByText('from Ahoy', {}, { timeout: 4000 })).toBeInTheDocument()
    expect(screen.getByText('Asking your machine for the session…')).toBeInTheDocument()
  })

  it('is there when one comes back, while the machine is asked again', async () => {
    const talk = serve()
    talk.say('from Ahoy')
    renderApp('/agents/w-1')
    await send({ reset: true, entries: [entry('1', { text: 'hello' })], doing: { what: 'thinking' } })
    await screen.findByText('hello')
    expect(screen.getByText('Thinking')).toBeInTheDocument()
    await userEvent.click(within(screen.getByRole('navigation', { name: 'Agent' })).getByRole('link', { name: 'Settings' }))
    await waitFor(() => expect(screen.queryByText('hello')).not.toBeInTheDocument())
    await userEvent.click(within(screen.getByRole('navigation', { name: 'Agent' })).getByRole('link', { name: 'Session' }))
    expect(await screen.findByText('hello')).toBeInTheDocument()
    expect(looks()).toHaveLength(2)
    expect(screen.getByText('from Ahoy')).toBeInTheDocument()
    expect(screen.queryByText('Thinking')).not.toBeInTheDocument()
    await send({ view: 'w', reset: true, entries: [entry('1', { text: 'another session' })] })
    expect(await screen.findByText('another session')).toBeInTheDocument()
    expect(screen.queryByText('hello')).not.toBeInTheDocument()
  })

  it('stops looking when the page is left', async () => {
    serve()
    const { unmount } = renderApp('/agents/w-1')
    await waitFor(() => expect(looks()).toHaveLength(1))
    unmount()
    expect(looks()[0]!.readyState).toBe(FakeEventSource.CLOSED)
  })
})
