import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { NoticeSource, Recipe, Paginated, Person, Room, RoomMember, Schedule } from '@/lib/api'
import { choose, json, makeMe, mockFetch, renderApp } from '@/test/utils'

const READ = ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read']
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

const github: Recipe = {
  id: 'github',
  name: 'GitHub',
  about: 'Pull requests',
  setup: 'Open **Settings → Webhooks**.',
  signed: 'ours',
  events: [
    { id: 'issue_opened', name: 'An issue is opened', usual: true },
    { id: 'push', name: 'Commits are pushed', usual: false },
  ],
}

const room = (me = writer, r: Room = launch, members = [ann, bob, bot]) => ({
  'GET /api/v1/me': json(me),
  'GET /api/v1/rooms/r-1': json(r),
  'GET /api/v1/rooms/r-1/members?limit=200&offset=0': list(...members),
  'GET /api/v1/rooms/r-1/invitations?offset=0': list(),
  'GET /api/v1/rooms/r-1/notices?offset=0': list(),
  'GET /api/v1/recipes': json({ items: [github] }),
  'GET /api/v1/rooms/r-1/schedules?offset=0': list(),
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

const row = (name: string) => screen.findByRole('listitem', { name })

/** Opens what else can be done with a member. */
const more = async (name: string) => userEvent.click(await screen.findByRole('button', { name: `More about ${name}` }))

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
    expect(within(mine).getByText('Owner')).toBeInTheDocument()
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
    await choose(screen.getByRole('combobox', { name: 'Who can join' }), 'Everyone in the server')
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

  it('makes a private one unless told otherwise, and keeps what was typed when it is refused', async () => {
    const { fetch } = mockFetch({
      ...room(),
      'POST /api/v1/rooms': json({ error: { code: 'CONFLICT', message: 'there is already a channel #x' } }, 409),
    })
    renderApp('/rooms')
    await userEvent.click(await screen.findByRole('button', { name: 'New channel' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Create channel' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('there is already a channel #x')
    expect(sent(fetch, 'POST')).toMatchObject({ visibility: 'private', join_policy: 'invite' })
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('x')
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
    await choose(within(bobRow).getByRole('combobox', { name: 'Role of Bob' }), 'Admin')
    expect(sent(fetch, 'PATCH')).toEqual({ role: 'admin' })

    await more('Bob')
    await userEvent.click(screen.getByRole('menuitem', { name: 'Make owner…' }))
    expect(calls).not.toContain('POST /api/v1/rooms/r-1/transfer')
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Make owner' }))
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

  it('changes how its agents take part, one setting at a time', async () => {
    let stored = launch
    const changes: unknown[] = []
    const { fetch } = mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1': () => json(stored),
      'PATCH /api/v1/rooms/r-1': () => {
        const change = JSON.parse(String(fetch.mock.calls.at(-1)?.[1]?.body)) as Partial<Room>
        changes.push(change)
        stored = { ...stored, ...change }
        return json(stored)
      },
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('switch', { name: 'Pause all agents', checked: false }))
    expect(await screen.findByRole('switch', { name: 'Pause all agents', checked: true })).toBeInTheDocument()

    await choose(screen.getByRole('combobox', { name: 'When they answer' }), 'To any message')
    expect(await screen.findByText('They read every message as it arrives, and may answer it.')).toBeInTheDocument()
    await choose(screen.getByRole('combobox', { name: 'Changes to the context' }), 'Ask for approval')
    expect(await screen.findByText('A person approves what agents write in the context.')).toBeInTheDocument()
    expect(changes).toEqual([{ agents_paused: true }, { wake_mode: 'always' }, { context_requires_approval: true }])
  })

  it('going back to private also closes the door', async () => {
    const { fetch } = mockFetch({
      ...room(writer, { ...launch, visibility: 'team', join_policy: 'open' }),
      'PATCH /api/v1/rooms/r-1': json(launch),
    })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByRole('combobox', { name: 'How people join' })).toHaveTextContent('Anyone can join')
    await choose(screen.getByRole('combobox', { name: 'Who can see it' }), 'Only its members')
    expect(sent(fetch, 'PATCH')).toEqual({ visibility: 'private', join_policy: 'invite' })
  })

  it('offers agents only the roles they can have, and says when the owner caps them', async () => {
    mockFetch(room())
    renderApp('/rooms/r-1/settings')
    const agent = await row('Laptop')
    expect(within(agent).getByText(/Acts as observer, like its owner/)).toBeInTheDocument()
    await userEvent.click(within(agent).getByRole('combobox'))
    expect(screen.getByRole('option', { name: 'Member' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Observer' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: 'Admin' })).not.toBeInTheDocument()
    await more('Laptop')
    expect(screen.getByRole('menuitem', { name: 'Remove from channel…' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Make owner…' })).not.toBeInTheDocument()
  })

  it('adds several who are not in yet, found by name without its accents', async () => {
    const { fetch } = mockFetch({
      ...room(),
      'GET /api/v1/people?limit=200&offset=0': list(
        person('u-2', 'bob'),
        { ...person('u-3', 'cat'), name: 'Cat Núñez' },
        { ...person('u-4', 'dan'), name: 'Dan Díaz' },
      ),
      'POST /api/v1/rooms/r-1/members': () => json({ ...bob, id: 'm-9' }, 201),
    })
    renderApp('/rooms/r-1/settings')
    await row('Bob')
    await userEvent.click(screen.getByRole('button', { name: 'Add people…' }))
    const dialog = screen.getByRole('dialog', { name: 'Add to #launch' })
    expect(await within(dialog).findAllByRole('option')).toHaveLength(2)
    const search = within(dialog).getByRole('combobox', { name: /^Search/ })
    await userEvent.type(search, 'nunez{Enter}')
    expect(within(dialog).getAllByRole('option')).toHaveLength(1)
    await userEvent.clear(search)
    await userEvent.click(within(dialog).getByRole('option', { name: 'Dan Díaz' }))
    await choose(within(dialog).getByRole('combobox', { name: 'Role' }), 'Observer')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add 2' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    const added = fetch.mock.calls.filter(([, init]) => init?.method === 'POST').map(([, init]) => JSON.parse(String(init?.body)))
    expect(added).toEqual([
      { user_id: 'u-3', role: 'observer' },
      { user_id: 'u-4', role: 'observer' },
    ])
  })

  it('keeps chosen only who could not be added', async () => {
    let left = 1
    mockFetch({
      ...room(),
      'GET /api/v1/people?limit=200&offset=0': list(person('u-3', 'cat'), person('u-4', 'dan')),
      'POST /api/v1/rooms/r-1/members': () =>
        left-- > 0 ? json({ ...bob, id: 'm-9' }, 201) : json({ error: { code: 'BUSINESS', message: 'the channel is full' } }, 422),
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Add people…' }))
    for (const option of await screen.findAllByRole('option')) await userEvent.click(option)
    await userEvent.click(screen.getByRole('button', { name: 'Add 2' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the channel is full')
    expect(screen.getByRole('button', { name: 'Add 1' })).toBeEnabled()
  })

  it('finds a member among many', async () => {
    const many = Array.from({ length: 60 }, (_, i) => ({ ...bob, id: `m-${i}`, user_id: `u-${i}`, name: `Person ${i}`, handle: `p${i}` }))
    mockFetch(room(writer, launch, many))
    renderApp('/rooms/r-1/settings')
    const members = await screen.findByRole('list', { name: 'Members' })
    expect(within(members).getAllByRole('listitem')).toHaveLength(50)
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search members' }), 'p57')
    expect(within(members).getAllByRole('listitem')).toHaveLength(1)
    expect(within(members).getByText('Person 57')).toBeInTheDocument()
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
    await row('Desk')
    expect(within(await row('Bob')).queryByRole('button')).not.toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Role of Desk' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit name and topic' })).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Pause all agents' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Delete channel' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Leave channel' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add your agents…' }))
    expect(await screen.findByText('All your agents are already here.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await more('Desk')
    await userEvent.click(screen.getByRole('menuitem', { name: 'Remove from channel…' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }))
    expect(calls).toContain('DELETE /api/v1/rooms/r-1/members/m-3')
  })

  it('each person decides when their own agent answers there', async () => {
    const mine: RoomMember = { ...bot, id: 'm-4', user_id: 'u-1', handle: 'ann/mac', name: 'Mac' }
    const { fetch } = mockFetch({ ...room(writer, launch, [ann, bob, bot, mine]), 'PUT /api/v1/rooms/r-1/members/m-4/hears': json({ ...mine, hears: 'notices' }) })
    renderApp('/rooms/r-1/settings')
    const agents = await screen.findByRole('list', { name: 'Your agents' })
    expect(within(agents).getAllByRole('combobox')).toHaveLength(1)
    await choose(within(agents).getByRole('combobox', { name: 'When Mac answers' }), 'Also to notices')
    expect(sent(fetch, 'PUT')).toEqual({ hears: 'notices' })
  })

  it('lets another system in, and shows its address once', async () => {
    const sentry: NoticeSource = { id: 'n-1', name: 'Sentry', kind: 'hook', seen_at: null, waiting: 0, tools: [], agents: [], hint: 'abcd', by: 'Bob', silent: true, created_at: '2026-01-02T12:00:00Z', last_used_at: null }
    const { fetch, calls } = mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1/notices?offset=0': list(sentry),
      'POST /api/v1/rooms/r-1/notices': json({ id: 'n-2', name: 'CI', url: 'https://ahoy.test/hooks/ahn_1' }, 201),
      'DELETE /api/v1/rooms/r-1/notices/n-1': new Response(null, { status: 204 }),
    })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByText(/Bob is no longer in this channel/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add a connector…' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'CI')
    await userEvent.click(screen.getByRole('button', { name: 'Create address' }))
    expect(await screen.findByRole('textbox', { name: 'Webhook address' })).toHaveValue('https://ahoy.test/hooks/ahn_1')
    expect(sent(fetch, 'POST')).toEqual({ name: 'CI', kind: 'hook' })
    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(screen.queryByRole('textbox', { name: 'Webhook address' })).not.toBeInTheDocument()

    const systems = screen.getByRole('list', { name: 'Connectors' })
    await userEvent.click(within(systems).getByRole('button', { name: 'Remove' }))
    await userEvent.click(within(within(systems).getByRole('group')).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(calls).toContain('DELETE /api/v1/rooms/r-1/notices/n-1'))
  })

  it('connects GitHub: what it tells, an example, and what to write there', async () => {
    const { fetch } = mockFetch({
      ...room(),
      'POST /api/v1/rooms/r-1/notices/try': json({ recipe: github, event: github.events[1], thread: 'a/b main', text: '**ann** pushed' }),
      'POST /api/v1/rooms/r-1/notices': json({ id: 'n-2', name: 'GitHub', url: 'https://ahoy.test/hooks/ahn_1', signing_key: 'k-1' }, 201),
    })
    const posted = () => fetch.mock.calls.filter(([, init]) => init?.method === 'POST').map(([, init]) => JSON.parse(String(init?.body)) as unknown)
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Add a connector…' }))
    await choose(screen.getByRole('combobox', { name: 'What it does' }), 'GitHub')
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('GitHub')
    expect(screen.getByRole('switch', { name: 'An issue is opened' })).toBeChecked()
    await userEvent.click(screen.getByRole('switch', { name: 'Commits are pushed' }))

    await userEvent.click(screen.getByRole('button', { name: 'Try it with an example…' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Headers' }), { target: { value: 'X-GitHub-Event: push\nnothing' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Body' }), { target: { value: '{"ref":"main"}' } })
    await userEvent.click(screen.getByRole('button', { name: 'See the message' }))
    expect(await screen.findByText('ann')).toBeInTheDocument()
    expect(screen.getByText(/in the thread “a\/b main”/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Create address' }))
    expect(await screen.findByRole('textbox', { name: 'Signing key' })).toHaveValue('k-1')
    expect(screen.getByRole('textbox', { name: 'Webhook address' })).toHaveValue('https://ahoy.test/hooks/ahn_1')
    expect(screen.getByText('Settings → Webhooks')).toBeInTheDocument()
    expect(posted()).toEqual([
      { recipe: 'github', headers: { 'X-GitHub-Event': 'push' }, body: '{"ref":"main"}' },
      { name: 'GitHub', kind: 'hook', recipe: 'github', events: ['issue_opened', 'push'] },
    ])
  })

  it('reads a recipe of yours before it creates anything, and changes one', async () => {
    const shop: Recipe = { name: 'Shop', about: '', setup: '', signed: 'theirs', events: [{ id: 'paid', name: 'An order is paid', usual: true }] }
    const source: NoticeSource = {
      id: 'n-1', name: 'Store', kind: 'hook', hint: 'abcd', by: 'Ann', silent: false, waiting: 0, tools: [], agents: [],
      created_at: '2026-01-02T12:00:00Z', last_used_at: null, seen_at: null,
      recipe: { ...shop, text: 'version: 1', chosen: ['paid'], needs_key: true },
    }
    let broken = true
    const { fetch, calls } = mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1/notices?offset=0': list(source),
      'POST /api/v1/rooms/r-1/notices/try': () =>
        broken ? json({ error: { code: 'VALIDATION', message: 'recipe: line 2: there is no field "x" here' } }, 400) : json({ recipe: shop }),
      'POST /api/v1/rooms/r-1/notices': json({ id: 'n-2', name: 'Shop', url: 'https://ahoy.test/hooks/ahn_1' }, 201),
      'PATCH /api/v1/rooms/r-1/notices/n-1': new Response(null, { status: 204 }),
    })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByText(/It needs its signing key/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add a connector…' }))
    await choose(screen.getByRole('combobox', { name: 'What it does' }), 'With a recipe of yours')
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Shop')
    fireEvent.change(screen.getByRole('textbox', { name: 'Recipe' }), { target: { value: 'version: 1' } })
    await userEvent.click(screen.getByRole('button', { name: 'Read the recipe' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('there is no field "x" here')
    broken = false
    await userEvent.click(screen.getByRole('button', { name: 'Read the recipe' }))
    expect(await screen.findByRole('switch', { name: 'An order is paid' })).toBeChecked()
    await userEvent.click(screen.getByRole('button', { name: 'Create address' }))
    expect(await screen.findByText(/Shop gives you a signing key/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Done' }))

    await userEvent.click(screen.getByRole('button', { name: 'Change Store' }))
    await userEvent.type(screen.getByLabelText('Signing key'), ' s3cret ')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(calls).toContain('PATCH /api/v1/rooms/r-1/notices/n-1'))
    expect(sent(fetch, 'PATCH')).toEqual({ events: ['paid'], signing_key: 's3cret' })
  })

  it('links a phone to a connector with the code that it gives', async () => {
    const app: NoticeSource = {
      id: 'n-1', name: 'WhatsApp', kind: 'app', seen_at: null, waiting: 0, tools: [], agents: [], hint: 'abcd', by: 'Ann', silent: false,
      created_at: '2026-01-02T12:00:00Z', last_used_at: null, pairing: { state: 'needed', problem: 'The phone closed the session.' },
    }
    const answers = [
      { state: 'needed', connected: false },
      { state: 'code', code: '2@abc', how: 'In the phone: Linked devices', connected: true },
      { state: 'done', account: '+51 999', connected: true },
    ]
    let linked = false
    mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1/notices?offset=0': () => list(linked ? { ...app, pairing: { state: 'done', account: '+51 999' } } : app),
      'POST /api/v1/rooms/r-1/notices/n-1/pairing': () => {
        const next = answers.shift()
        linked = next?.state === 'done'
        return json(next)
      },
    })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByText('Not linked: The phone closed the session.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Link a phone to WhatsApp' }))
    const dialog = screen.getByRole('dialog', { name: 'Link a phone to WhatsApp' })
    expect(await within(dialog).findByText(/The connector is not running/)).toBeInTheDocument()
    expect(await within(dialog).findByTitle('Code to scan with the phone', {}, { timeout: 4000 })).toBeInTheDocument()
    expect(within(dialog).getByText('In the phone: Linked devices')).toBeInTheDocument()
    expect(await within(dialog).findByText('Linked · +51 999', {}, { timeout: 4000 })).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }))
    expect(await screen.findByText('Linked · +51 999')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Link a phone to WhatsApp' })).not.toBeInTheDocument()
  }, 15_000)

  it('gives a key to an app that writes for people outside, and lets another take charge', async () => {
    const app: NoticeSource = {
      id: 'n-1', name: 'WhatsApp', kind: 'app', hint: 'abcd', by: 'Bob', silent: true, waiting: 2, tools: [], agents: [],
      created_at: '2026-01-02T12:00:00Z', last_used_at: null, seen_at: null,
    }
    const { fetch, calls } = mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1/notices?offset=0': list(app),
      'POST /api/v1/rooms/r-1/notices': json({ id: 'n-2', name: 'Shop', key: 'ahc_1' }, 201),
      'POST /api/v1/rooms/r-1/notices/n-1/adopt': new Response(null, { status: 204 }),
    })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByText(/2 messages wait to be sent/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Take charge' }))
    await waitFor(() => expect(calls).toContain('POST /api/v1/rooms/r-1/notices/n-1/adopt'))
    await userEvent.click(screen.getByRole('button', { name: 'Add a connector…' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Shop')
    await choose(screen.getByRole('combobox', { name: 'What it does' }), 'Talks with people')
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }))
    expect(await screen.findByRole('textbox', { name: 'Key' })).toHaveValue('ahc_1')
    expect(fetch.mock.calls.map(([, init]) => init?.body)).toContain(JSON.stringify({ name: 'Shop', kind: 'app' }))
  })

  it('gives a connector to an agent, which may only do what is chosen', async () => {
    const chat: NoticeSource = {
      id: 'n-1', name: 'WhatsApp', kind: 'app', hint: 'abcd', by: 'Ann', silent: false, waiting: 0,
      created_at: '2026-01-02T12:00:00Z', last_used_at: null, seen_at: null, agents: [],
      tools: [{ name: 'reply', description: 'x', for: 'customer' }, { name: 'list_all', description: 'Every booking.', for: 'team' }],
    }
    const mine: RoomMember = { ...bot, id: 'm-4', user_id: 'u-1', workspace_id: 'w-1', handle: 'ann/mac', name: 'Mac' }
    const { fetch, calls } = mockFetch({
      ...room(undefined, launch, [ann, bob, bot, mine]),
      'GET /api/v1/rooms/r-1/notices?offset=0': list(chat),
      'PUT /api/v1/rooms/r-1/notices/n-1/agents/w-1': new Response(null, { status: 204 }),
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Give it to an agent…' }))
    await choose(await screen.findByRole('combobox', { name: 'Agent' }), 'Mac')
    await choose(screen.getByRole('combobox', { name: 'Answer people outside' }), 'With your approval')
    expect(screen.getByText(/Never while it attends to someone outside/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(calls).toContain('PUT /api/v1/rooms/r-1/notices/n-1/agents/w-1'))
    expect(sent(fetch, 'PUT')).toEqual({ tools: { reply: 'ask' } })
  })

  it('leaves a message for some days of the week', async () => {
    const { fetch } = mockFetch({
      ...room(makeMe({ permissions: [...READ, 'ahoy:room:write', 'ahoy:message:send'] })),
      'GET /api/v1/rooms/r-1/schedules?offset=0': list<Schedule>({
        id: 's-1', body: 'Daily?', timezone: 'America/Lima', time: '09:30', weekdays: [1, 2, 3, 4, 5], next_at: '2026-01-02T14:30:00Z', stopped: false,
      }),
      'POST /api/v1/rooms/r-1/schedules': json({}, 201),
    })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByText(/Monday to Friday at 09:30 \(America\/Lima\)/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Schedule a message…' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Message' }), '@bob/laptop report')
    await userEvent.click(screen.getByRole('button', { name: 'Every week' }))
    await userEvent.click(screen.getByRole('button', { name: 'Monday' }))
    await userEvent.click(screen.getByRole('button', { name: 'Schedule' }))
    await waitFor(() =>
      expect(sent(fetch, 'POST')).toEqual({
        body: '@bob/laptop report',
        timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
        time: '09:00',
        weekdays: [2, 3, 4, 5],
      }),
    )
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

  it('edits its name and shows a refusal without losing what was typed', async () => {
    let refuse = true
    const { fetch } = mockFetch({
      ...room(),
      'PATCH /api/v1/rooms/r-1': () =>
        refuse ? json({ error: { code: 'CONFLICT', message: 'there is already a channel #ship' } }, 409) : json(launch),
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Edit name and topic' }))
    const address = screen.getByRole('textbox', { name: 'Address' })
    await userEvent.clear(address)
    await userEvent.type(address, 'ship')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent('there is already a channel #ship')
    expect(address).toHaveValue('ship')
    expect(sent(fetch, 'PATCH')).toMatchObject({ slug: 'ship', name: 'Launch' })
    refuse = false
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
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
