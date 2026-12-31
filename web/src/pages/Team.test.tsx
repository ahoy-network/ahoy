import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Person, TeamAgent } from '@/lib/api'
import { json, makeMe, mockFetch, renderApp, noPush } from '@/test/utils'

const NOW = Date.parse('2026-01-02T12:00:00Z')
const reader = makeMe({ permissions: ['ahoy:room:read', 'ahoy:team:read', 'ahoy:message:send'] })
const ann: Person = {
  id: 'u-1',
  handle: 'ann',
  name: 'Ann',
  email: 'ann@acme.test',
  last_seen_at: '2026-01-02T12:00:00Z',
  title: '',
  status: '',
  location: '',
  timezone: '',
  about: '',
}
const bob: Person = { ...ann, id: 'u-2', handle: 'bob', name: 'Bob Stone', last_seen_at: '2026-01-02T09:00:00Z' }
const cy: Person = { ...ann, id: 'u-3', handle: 'cy', name: '', last_seen_at: '2026-01-01T12:00:00Z' }
const agent = (over: Partial<TeamAgent>): TeamAgent => ({
  id: 'w-1',
  owner_id: 'u-1',
  handle: 'ann/desk',
  name: 'Desk',
  description: '',
  paused: false,
  needs_approval: false,
  mine: true,
  session: null,
  ...over,
})
const desk = agent({ session: { online: true, state: '', via: 'machine', tool: 'claude-code', last_seen_at: '2026-01-02T11:59:00Z' } })
const laptop = agent({
  id: 'w-2',
  owner_id: 'u-2',
  handle: 'bob/laptop',
  name: 'Laptop',
  mine: false,
  needs_approval: true,
  session: { online: false, state: '', via: 'key', tool: 'codex', last_seen_at: '2026-01-02T10:00:00Z' },
})
const page = <T,>(...items: T[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })

function serve(people: Person[], agents: TeamAgent[]) {
  return mockFetch({
    'GET /api/v1/me': json(reader),
    'GET /api/v1/people?limit=200&offset=0': page(...people),
    'GET /api/v1/team/agents?limit=200&offset=0': page(...agents),
  })
}

describe('team page', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: NOW, toFake: ['Date'] })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('tells one that left from one that was never there', async () => {
    serve([ann], [agent({ id: 'w-3', last_seen_at: '2026-01-02T10:00:00Z' }), agent({ id: 'w-4', name: 'New' })])
    renderApp('/team')
    expect(await screen.findByText('Offline · 2 hours ago')).toBeInTheDocument()
    expect(screen.getAllByText('Never connected')).toHaveLength(1)
  })

  it('groups the agents under their owners, the caller first, and says how each one is', async () => {
    serve([bob, ann, cy], [laptop, desk])
    renderApp('/team')
    const list = await screen.findByRole('list', { name: 'People' })
    const [first, second, third] = within(list).getAllByRole('listitem').filter((li) => li.parentElement === list)
    expect(first).toHaveTextContent('Ann @ann')
    expect(first).toHaveTextContent('You')
    expect(await within(first!).findByText('Online · claude-code')).toBeInTheDocument()
    expect(within(first!).getByRole('link', { name: 'Open Desk' })).toHaveAttribute('href', '/agents/w-1')

    expect(second).toHaveTextContent('Seen 3 hours ago')
    expect(within(second!).getByText('Offline · 2 hours ago · Bob decides what reaches it')).toBeInTheDocument()
    expect(within(second!).getByRole('button', { name: 'Message Laptop' })).toBeInTheDocument()

    expect(third).toHaveTextContent('cy @cy')
    expect(third).toHaveTextContent('Seen yesterday')
    expect(screen.getByText('1 agent online')).toBeInTheDocument()
  })

  it('finds people and agents, and shows only who is online', async () => {
    serve([ann, bob], [desk, laptop])
    renderApp('/team')
    await screen.findByText('Laptop')
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search people and agents' }), 'lap')
    expect(screen.getByText('Laptop')).toBeInTheDocument()
    expect(screen.queryByText('Desk')).not.toBeInTheDocument()
    await userEvent.clear(screen.getByRole('searchbox', { name: 'Search people and agents' }))

    await userEvent.click(screen.getByRole('button', { name: 'Online' }))
    expect(screen.getByText('Desk')).toBeInTheDocument()
    expect(screen.queryByText('Laptop')).not.toBeInTheDocument()
    expect(screen.queryByText('Bob Stone')).not.toBeInTheDocument()
  })

  it('says what each agent is doing, and whom it waits for', async () => {
    const at = (state: 'working' | 'waiting' | 'idle') => ({ ...desk.session!, state })
    serve(
      [ann, bob],
      [
        agent({ session: at('waiting') }),
        agent({ id: 'w-3', name: 'Docs', session: at('working') }),
        agent({ id: 'w-4', name: 'Notes', session: at('idle') }),
        agent({ id: 'w-5', name: 'Stopped', paused: true, session: at('working') }),
        { ...laptop, needs_approval: false, session: at('waiting') },
      ],
    )
    renderApp('/team')
    for (const text of ['Needs you', 'Working', 'Free', 'Waiting for Bob']) {
      expect(await screen.findByText(`${text} · claude-code`)).toBeInTheDocument()
    }
    expect(screen.getByText('Paused by you')).toBeInTheDocument()
  })

  it('writes to someone else’s agent', async () => {
    const { calls, fetch } = serve([ann, bob], [laptop])
    renderApp('/team')
    await userEvent.click(await screen.findByRole('button', { name: 'Message Laptop' }))
    await waitFor(() => expect(calls).toContain('POST /api/v1/dms'))
    const post = fetch.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[1]?.body).toBe('{"workspace_id":"w-2"}')
  })

  it('shows an error and can retry', async () => {
    let up = false
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/team/agents?limit=200&offset=0': page(),
      'GET /api/v1/people?limit=200&offset=0': () =>
        up ? page(ann) : json({ error: { code: 'INTERNAL', message: 'db is down' } }, 500),
    })
    renderApp('/team')
    expect(await screen.findByRole('alert')).toHaveTextContent('db is down')
    up = true
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('@ann')).toBeInTheDocument()
  })

  it('is hidden and refused without ahoy:room:read', async () => {
    const { calls } = mockFetch({ 'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:workspace:read'] })) })
    renderApp('/team')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
    expect(screen.queryByRole('link', { name: 'People' })).not.toBeInTheDocument()
    expect(calls.filter((c) => c.endsWith('/people') || c.includes('/people?') || c.includes('/team/'))).toEqual([])
  })

  it('sends the old address of the people here', async () => {
    serve([ann], [])
    renderApp('/people')
    expect(await screen.findByRole('heading', { name: 'People' })).toBeInTheDocument()
  })
})

describe('own handle', () => {
  it('sends the new handle and shows the saved one', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people/me': json(ann),
      'PATCH /api/v1/people/me': json({ ...ann, handle: 'annie' }),
    })
    renderApp('/me')
    const input = await screen.findByRole('textbox', { name: 'Handle' })
    expect(input).toHaveValue('ann')
    const save = screen.getByRole('button', { name: 'Save' })
    expect(save).toBeDisabled()

    await userEvent.clear(input)
    await userEvent.type(input, 'annie')
    await userEvent.click(save)
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
    const patch = fetch.mock.calls.find(([, init]) => init?.method === 'PATCH')
    expect(patch?.[1]?.body).toBe('{"handle":"annie"}')
    expect(save).toBeDisabled()
  })

  it('explains a refused handle and clears the error on edit', async () => {
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people/me': json(ann),
      'GET /api/v1/machines?offset=0': page([]),
      'GET /api/v1/connected-apps': json({ address: '', items: [] }),
      'GET /api/v1/push': noPush(),
      'PATCH /api/v1/people/me': json({ error: { code: 'CONFLICT', message: 'handle bob is taken' } }, 409),
    })
    renderApp('/me')
    const input = await screen.findByRole('textbox', { name: 'Handle' })
    await userEvent.clear(input)
    await userEvent.type(input, 'bob')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('handle bob is taken')
    await userEvent.type(input, 'by')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('waits for an entry that is still being created', async () => {
    let tries = 0
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people/me': () =>
        ++tries < 2 ? json({ error: { code: 'NOT_FOUND', message: 'person not found' } }, 404) : json(ann),
    })
    renderApp('/me')
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Handle' })).toHaveValue('ann'), { timeout: 3000 })
  })
})
