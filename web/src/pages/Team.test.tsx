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
const bob: Person = { ...ann, id: 'u-2', handle: 'bob', name: 'Bob Stone', online: true, seen_at: '2026-01-02T11:59:50Z' }
const cy: Person = { ...ann, id: 'u-3', handle: 'cy', name: '', seen_at: '2026-01-01T12:00:00Z' }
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

describe('writing to someone', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: NOW, toFake: ['Date'] })
  })
  afterEach(() => {
    vi.useRealTimers()
  })
  const start = async () => {
    renderApp('/chats')
    await userEvent.click(await screen.findByRole('button', { name: 'New direct message' }))
    return screen.findByRole('dialog', { name: 'New message' })
  }
  const offered = () => screen.getAllByRole('option').map((o) => o.lastElementChild!.previousElementSibling!.textContent)

  it('offers everyone but the caller, who is here first, and then the agents of others', async () => {
    serve([ann, cy, bob, { ...bob, id: 'u-4', handle: 'dee', name: 'Dee', online: false, seen_at: undefined }], [desk, laptop])
    await start()
    await screen.findByRole('option', { name: 'Laptop' })
    expect(offered()).toEqual([
      'Bob StoneOnline',
      'cySeen yesterday',
      'Dee@dee', // it is not known, or they hide it
      'LaptopBob’s agent · Offline · 2 hours ago · Bob decides what reaches it',
    ])
  })

  it('finds a person, or an agent by its owner, and writes to the one chosen', async () => {
    const { calls, fetch } = serve([ann, bob, cy], [laptop])
    const dialog = await start()
    await screen.findByRole('option', { name: 'Laptop' })
    await userEvent.type(within(dialog).getByRole('combobox', { name: 'Search people and agents' }), 'bob')
    expect(offered()).toHaveLength(2)
    await userEvent.keyboard('{ArrowDown}{Enter}')
    await waitFor(() => expect(calls).toContain('POST /api/v1/dms'))
    const post = fetch.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[1]?.body).toBe('{"workspace_id":"w-2"}')
  })

  it('invites whoever is not there, if the caller may', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: [...reader.permissions, 'ahoy:room:write'] })),
      'GET /api/v1/people?limit=200&offset=0': page(ann),
      'GET /api/v1/team/agents?limit=200&offset=0': page(),
      'GET /api/v1/team/door': json({ policy: 'everyone', paused: false }),
    })
    const dialog = await start()
    expect(await within(dialog).findByText('There is nobody else yet.')).toBeInTheDocument()
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Invite someone new…' }))
    expect(screen.queryByRole('dialog', { name: 'New message' })).not.toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: /Invite/ })).toBeInTheDocument()
  })

  it('says when the people cannot be read', async () => {
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/team/agents?limit=200&offset=0': page(),
      'GET /api/v1/people?limit=200&offset=0': json({ error: { code: 'INTERNAL', message: 'db is down' } }, 500),
    })
    expect(await within(await start()).findByRole('alert')).toHaveTextContent('db is down')
  })

  it('is hidden and refused without ahoy:room:read', async () => {
    const { calls } = mockFetch({ 'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:workspace:read'] })) })
    renderApp('/team')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
    expect(screen.queryByRole('link', { name: 'People' })).not.toBeInTheDocument()
    expect(calls.filter((c) => c.endsWith('/people') || c.includes('/people?') || c.includes('/team/'))).toEqual([])
  })

  it('sends the old address of the people to the chats', async () => {
    serve([ann], [])
    renderApp('/team')
    expect(await screen.findByRole('heading', { name: 'Activity' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'People' })).not.toBeInTheDocument()
  })
})

describe('own presence', () => {
  it('is hidden and shown again, and says what that means', async () => {
    let hides = false
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people/me': () => json({ ...ann, hides_presence: hides }),
      'PUT /api/v1/people/me/presence': () => json({ ...ann, hides_presence: (hides = !hides) }),
    })
    renderApp('/me')
    const shows = await screen.findByRole('switch', { name: 'Show when you are online' })
    expect(shows).toBeChecked()
    await userEvent.click(shows)
    expect(await screen.findByText(/you do not see it of them/)).toBeInTheDocument()
    expect(shows).not.toBeChecked()
    await userEvent.click(shows)
    await waitFor(() => expect(shows).toBeChecked())
    expect(fetch.mock.calls.filter(([, init]) => init?.method === 'PUT').map(([, init]) => init?.body)).toEqual(['{"hidden":true}', '{"hidden":false}'])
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
