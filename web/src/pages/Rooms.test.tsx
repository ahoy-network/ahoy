import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Paginated, Person, Room, RoomMember } from '@/lib/api'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const READ = ['ahoy:workspace:read', 'ahoy:room:read']
const writer = makeMe({ permissions: [...READ, 'ahoy:room:write'] })

function list<T>(...items: T[]): Response {
  return json({ items, page: { total: items.length, limit: 50, offset: 0 } } satisfies Paginated<T>)
}

const launch: Room = {
  id: 'r-1',
  kind: 'room',
  slug: 'launch',
  name: 'Launch',
  topic: 'Ship it',
  visibility: 'private',
  join_policy: 'invite',
  wake_mode: 'mention',
  context_requires_approval: false,
  default: false,
  agents_paused: false,
  role: 'owner',
  actions: ['post', 'edit_context', 'add_agents', 'manage', 'transfer', 'delete'],
  people: 2,
  agents: 1,
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const ann: RoomMember = {
  id: 'm-1',
  kind: 'person',
  user_id: 'u-1',
  handle: 'ann',
  name: 'Ann',
  role: 'owner',
  effective_role: 'owner',
  joined_at: '2026-01-02T12:00:00Z',
}
const bob: RoomMember = { ...ann, id: 'm-2', user_id: 'u-2', handle: 'bob', name: 'Bob', role: 'member', effective_role: 'member' }
const bot: RoomMember = {
  ...bob,
  id: 'm-3',
  kind: 'agent',
  workspace_id: 'w-2',
  handle: 'bob/laptop',
  name: 'Laptop',
  effective_role: 'observer',
}
const blank = { title: '', status: '', location: '', timezone: '', about: '' }
const person = (id: string, handle: string): Person => ({ id, handle, name: '', email: '', last_seen_at: '2026-01-02T12:00:00Z', ...blank })

const room = (me = writer, r: Room = launch, members = [ann, bob, bot]) => ({
  'GET /api/v1/me': json(me),
  'GET /api/v1/rooms/r-1': json(r),
  'GET /api/v1/rooms/r-1/members?offset=0': list(...members),
  'GET /api/v1/rooms/r-1/invitations?offset=0': list(),
  'GET /api/v1/people?limit=200&offset=0': list(person('u-1', 'ann'), person('u-2', 'bob'), person('u-3', 'cat')),
  'GET /api/v1/workspaces?limit=200&offset=0': list(),
  'GET /api/v1/rooms?joined=true&offset=0': list(),
  'GET /api/v1/rooms?joined=false&offset=0': list(),
})

/** The body sent by the first request with this method. */
function sent(fetch: ReturnType<typeof mockFetch>['fetch'], method: string): unknown {
  const body = fetch.mock.calls.find(([, init]) => init?.method === method)?.[1]?.body
  return typeof body === 'string' ? JSON.parse(body) : body
}

const row = async (name: string) =>
  (await screen.findByText(name, { selector: 'li span' })).closest('li') as HTMLLIElement

describe('rooms page', () => {
  it('separates my rooms from the ones I could join', async () => {
    mockFetch({
      ...room(),
      'GET /api/v1/rooms?joined=true&offset=0': list(launch),
      'GET /api/v1/rooms?joined=false&offset=0': list({ ...launch, id: 'r-2', name: 'Lounge', slug: 'lounge', role: '' as const }),
    })
    renderApp('/rooms')
    const mine = await screen.findByRole('list', { name: 'Your channels' })
    expect(within(mine).getByRole('link', { name: 'Launch' })).toHaveAttribute('href', '/rooms/r-1')
    expect(within(mine).getByText('owner')).toBeInTheDocument()
    expect(within(mine).getByText('2 people · 1 agent')).toBeInTheDocument()
    const others = await screen.findByRole('list', { name: 'Other channels in the server' })
    expect(within(others).getByRole('link', { name: 'Lounge' })).toBeInTheDocument()
  })

  it('creates a room, deriving its address from the name, and opens it', async () => {
    const { fetch } = mockFetch({ ...room(), 'POST /api/v1/rooms': json(launch, 201) })
    renderApp('/rooms')
    await userEvent.click(await screen.findByRole('button', { name: 'New channel' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Lanzamiento Q3 ñandú!')
    expect(screen.getByRole('textbox', { name: 'Address' })).toHaveValue('lanzamiento-q3-nandu')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Who can find it' }), 'team')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'How people get in' }), 'open')
    await userEvent.click(screen.getByRole('button', { name: 'Create channel' }))
    expect(await screen.findByRole('heading', { name: '#launch' })).toBeInTheDocument()
    expect(sent(fetch, 'POST')).toEqual({
      slug: 'lanzamiento-q3-nandu',
      name: 'Lanzamiento Q3 ñandú!',
      topic: '',
      visibility: 'team',
      join_policy: 'open',
      wake_mode: 'mention',
      context_requires_approval: false,
    })
  })

  it('going back to private also closes the door', async () => {
    const { fetch } = mockFetch({
      ...room(),
      'POST /api/v1/rooms': json({ error: { code: 'CONFLICT', message: 'there is already a channel #x' } }, 409),
    })
    renderApp('/rooms')
    await userEvent.click(await screen.findByRole('button', { name: 'New channel' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'x')
    const visibility = screen.getByRole('combobox', { name: 'Who can find it' })
    await userEvent.selectOptions(visibility, 'team')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'How people get in' }), 'open')
    await userEvent.selectOptions(visibility, 'private')
    await userEvent.click(screen.getByRole('button', { name: 'Create channel' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('there is already a channel #x')
    expect(sent(fetch, 'POST')).toMatchObject({ visibility: 'private', join_policy: 'invite' })
  })

  it('does not offer to create without the permission', async () => {
    mockFetch(room(makeMe({ permissions: READ })))
    renderApp('/rooms')
    expect(await screen.findByText('You are not in any channel yet.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New channel' })).not.toBeInTheDocument()
  })
})

describe('room page', () => {
  it('lets the owner change roles, hand over, remove and delete', async () => {
    const { fetch, calls } = mockFetch({
      ...room(),
      'PATCH /api/v1/rooms/r-1/members/m-2': json({ ...bob, role: 'admin' }),
      'POST /api/v1/rooms/r-1/transfer': json({ ...launch, role: 'admin' }),
      'DELETE /api/v1/rooms/r-1': new Response(null, { status: 204 }),
    })
    renderApp('/rooms/r-1/settings')
    const bobRow = await row('Bob')
    await userEvent.selectOptions(within(bobRow).getByRole('combobox', { name: 'Role of Bob' }), 'admin')
    expect(sent(fetch, 'PATCH')).toEqual({ role: 'admin' })

    await userEvent.click(within(await row('Bob')).getByRole('button', { name: 'Make owner' }))
    expect(calls).not.toContain('POST /api/v1/rooms/r-1/transfer')
    await userEvent.click(within(await row('Bob')).getByRole('button', { name: 'Make owner' }))
    expect(sent(fetch, 'POST')).toEqual({ member_id: 'm-2' })

    const annRow = await row('Ann')
    expect(within(annRow).queryByRole('combobox')).not.toBeInTheDocument()
    expect(within(annRow).queryByRole('button')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Leave channel' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Delete channel' }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete channel' }))
    expect(await screen.findByRole('heading', { name: 'Channels' })).toBeInTheDocument()
    expect(calls).toContain('DELETE /api/v1/rooms/r-1')
  })

  it('pauses its agents, and changes what reaches them', async () => {
    let stored = launch
    const { fetch } = mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1': () => json(stored),
      'PATCH /api/v1/rooms/r-1': () => {
        stored = { ...launch, agents_paused: true }
        return json(stored)
      },
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('switch', { name: 'Pause agents', checked: false }))
    expect(sent(fetch, 'PATCH')).toEqual({ agents_paused: true })
    expect(await screen.findByRole('switch', { name: 'Pause agents', checked: true })).toBeInTheDocument()

    fetch.mockClear()
    await userEvent.click(screen.getByRole('button', { name: 'Edit settings' }))
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'What reaches its agents' }), 'always')
    await userEvent.selectOptions(
      screen.getByRole('combobox', { name: 'What agents write in its context' }),
      'Waits for a person to approve it',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(sent(fetch, 'PATCH')).toMatchObject({ slug: 'launch', wake_mode: 'always', context_requires_approval: true })
  })

  it('offers agents only the roles they can have, and says when the owner caps them', async () => {
    mockFetch(room())
    renderApp('/rooms/r-1/settings')
    const agent = await row('Laptop')
    const roles = within(within(agent).getByRole('combobox')).getAllByRole('option')
    expect(roles.map((o) => o.textContent)).toEqual(['member', 'observer'])
    expect(within(agent).queryByRole('button', { name: 'Make owner' })).not.toBeInTheDocument()
    expect(within(agent).getByText('Acts as observer, like its owner.')).toBeInTheDocument()
  })

  it('adds someone who is not in yet', async () => {
    const { fetch } = mockFetch({ ...room(), 'POST /api/v1/rooms/r-1/members': json({ ...bob, id: 'm-9' }, 201) })
    renderApp('/rooms/r-1/settings')
    await row('Bob')
    const form = await screen.findByRole('form', { name: 'Add person' })
    const picker = within(form).getByRole('combobox', { name: 'Person' })
    expect(within(picker).getAllByRole('option').map((o) => o.textContent)).toEqual(['Choose…', '@cat'])
    await userEvent.selectOptions(picker, 'u-3')
    await userEvent.selectOptions(within(form).getByRole('combobox', { name: 'Role' }), 'observer')
    await userEvent.click(within(form).getByRole('button', { name: 'Add person' }))
    expect(sent(fetch, 'POST')).toEqual({ user_id: 'u-3', role: 'observer' })
  })

  it('a member brings and removes their own agent, and nothing else', async () => {
    const mine: RoomMember = { ...bot, user_id: 'u-1', handle: 'ann/desk', name: 'Desk', effective_role: 'member' }
    const { calls } = mockFetch({
      ...room(writer, { ...launch, role: 'member', actions: ['add_agents'] }, [
        { ...bob, role: 'owner' },
        { ...ann, role: 'member' },
        mine,
      ]),
      'DELETE /api/v1/rooms/r-1/members/m-3': new Response(null, { status: 204 }),
    })
    renderApp('/rooms/r-1/settings')
    const desk = await row('Desk')
    expect(within(await row('Bob')).queryByRole('button')).not.toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Role of Desk' })).not.toBeInTheDocument()
    expect(screen.queryByRole('form', { name: 'Add person' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit settings' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Delete channel' })).not.toBeInTheDocument()
    expect(await screen.findByText('Create a workspace to bring your agent.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Leave channel' })).toBeInTheDocument()
    await userEvent.click(within(desk).getByRole('button', { name: 'Remove' }))
    await userEvent.click(within(desk).getByRole('button', { name: 'Remove' }))
    expect(calls).toContain('DELETE /api/v1/rooms/r-1/members/m-3')
  })

  it('joins an open room', async () => {
    let joined = false
    const open: Room = { ...launch, visibility: 'team', join_policy: 'open', role: '', actions: [] }
    mockFetch({
      ...room(writer),
      'GET /api/v1/rooms/r-1': () => json(joined ? { ...open, role: 'member', actions: ['add_agents'] } : open),
      'POST /api/v1/rooms/r-1/join': () => {
        joined = true
        return json(open)
      },
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Join channel' }))
    expect(await screen.findByRole('navigation', { name: 'Channel' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Join channel' })).not.toBeInTheDocument()
  })

  it('edits the settings and shows a refusal without losing what was typed', async () => {
    let refuse = true
    const { fetch } = mockFetch({
      ...room(),
      'PATCH /api/v1/rooms/r-1': () =>
        refuse ? json({ error: { code: 'CONFLICT', message: 'there is already a channel #ship' } }, 409) : json(launch),
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Edit settings' }))
    const address = screen.getByRole('textbox', { name: 'Address' })
    await userEvent.clear(address)
    await userEvent.type(address, 'ship')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('there is already a channel #ship')
    expect(address).toHaveValue('ship')
    expect(sent(fetch, 'PATCH')).toMatchObject({ slug: 'ship', name: 'Launch' })
    refuse = false
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('button', { name: 'Edit settings' })).toBeInTheDocument()
  })

  it('does not tell a hidden room from a missing one', async () => {
    mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1': json({ error: { code: 'NOT_FOUND', message: 'channel not found' } }, 404),
    })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByRole('alert')).toHaveTextContent('does not exist, or you don’t have access')
    expect(screen.getByRole('link', { name: 'See your channels' })).toHaveAttribute('href', '/rooms')
  })
})
