import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { BotRunner, ListedBot, Room, ServerBot, TeamAgent } from '@/lib/api'
import { crowded, sayPlace, stateOf } from '@/lib/bots'
import { FakeRoom } from '@/test/room'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const MEMBER = ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:message:send']
const ADMIN = [...MEMBER, 'ahoy:admin:access']
const agent = (over: Partial<TeamAgent> & Pick<TeamAgent, 'id' | 'name'>): TeamAgent => ({
  owner_id: 'u-1',
  handle: over.name.toLowerCase(),
  description: '',
  paused: false,
  needs_approval: false,
  mine: true,
  session: null,
  ...over,
})
const laptop = agent({ id: 'w-1', name: 'Laptop' })
const helper = agent({ id: 'w-2', name: 'Helper', bot: true, description: 'Reads the web' })
const theirs = agent({ id: 'w-3', name: 'Reports', bot: true, mine: false, owner_id: 'u-2' })
const people = json({
  items: [
    { id: 'u-1', handle: 'ann', name: 'Ann', last_seen_at: '2026-01-02T12:00:00Z' },
    { id: 'u-2', handle: 'bob', name: 'Bob', last_seen_at: '2026-01-02T12:00:00Z' },
  ],
  page: { total: 2, limit: 200, offset: 0 },
})
const listed = (over: Partial<ListedBot> & Pick<ListedBot, 'id' | 'name'>): ListedBot => ({
  kind: 'bot',
  owner_id: 'u-1',
  on: true,
  state: 'running',
  memory_mb: 1024,
  runner_id: 'm-1',
  ...over,
})
const of = (a: TeamAgent, ownerless = false): ServerBot => ({ id: a.id, owner_id: a.owner_id, handle: a.handle, name: a.name, ownerless })
const cellar: BotRunner = { id: 'm-1', name: 'Cellar', state: 'online', hint: 'ab12', memory_mb: 7755, cpus: 4, created_at: '2026-01-02T12:00:00Z' }
const attic: BotRunner = { ...cellar, id: 'm-2', name: 'Attic', state: 'silent', memory_mb: undefined, cpus: undefined }

function serve(permissions: string[], more: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions })),
    'GET /api/v1/team/agents?limit=200&offset=0': json({ items: [laptop, helper, theirs], page: { total: 3, limit: 200, offset: 0 } }),
    'GET /api/v1/people?limit=200&offset=0': people,
    'GET /api/v1/bots/runners': json([cellar]),
    'GET /api/v1/bots/runs': json([]),
    'GET /api/v1/admin/bots': json({ items: [of(helper), of(theirs)] }),
    ...more,
  })
}

const sent = (fetch: ReturnType<typeof mockFetch>['fetch'], method: string) =>
  fetch.mock.calls.filter(([, init]) => init?.method === method).map(([, init]) => JSON.parse(init!.body as string) as unknown)

describe('the bots of the server', () => {
  const then = '2026-01-02T12:00:00Z'
  const talk = (id: string, bot: TeamAgent): Room => ({
    id,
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
    people: 2,
    agents: 1,
    with: [
      {
        id: `m-${id}`,
        kind: 'agent',
        user_id: bot.owner_id,
        workspace_id: bot.id,
        handle: bot.handle,
        name: bot.name,
        role: 'member',
        effective_role: 'member',
        joined_at: then,
      },
    ],
    created_at: then,
    updated_at: then,
  })
  const dms = (...items: Room[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })

  it('are among the direct messages once there is one, apart from the agents of people', async () => {
    const { calls } = serve(MEMBER, { 'GET /api/v1/dms?limit=200&offset=0': dms(talk('d-1', helper), talk('d-2', theirs)) })
    renderApp('/team')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    const direct = await within(nav).findByRole('region', { name: 'Direct messages' })
    expect(await within(direct).findByRole('link', { name: /Helper · bot/ })).toHaveAttribute('href', '/agents/w-2')
    expect(within(direct).getByRole('link', { name: /Reports · bot/ })).toHaveAttribute('href', '/dms/d-2')
    expect(within(within(nav).getByRole('region', { name: 'Your agents' })).queryByText(/Helper/)).not.toBeInTheDocument()

    // What only an administrator may do is not asked for.
    expect(calls.filter((c) => c.includes('/bots/') || c.includes('/admin/'))).toEqual([])
  })

  it('are found by name before that, and are nowhere else beside', async () => {
    const opened = talk('d-9', theirs)
    const { calls } = serve(ADMIN, {
      'GET /api/v1/dms?limit=200&offset=0': dms(),
      'POST /api/v1/dms': json(opened, 201),
      'GET /api/v1/rooms/d-9': json(opened),
      'GET /api/v1/rooms/d-9/messages': ({ method, path }) => new FakeRoom('d-9').answer(method, path, undefined)!,
    })
    renderApp('/team')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    expect(await within(nav).findByRole('link', { name: /Laptop/ })).toBeInTheDocument()
    expect(within(nav).queryByText(/Helper|Reports|^Bots$/)).not.toBeInTheDocument()
    expect(within(nav).queryByRole('link', { name: 'New bot' })).not.toBeInTheDocument()

    await userEvent.click(within(nav).getByRole('button', { name: 'New direct message' }))
    await userEvent.keyboard('repor')
    await userEvent.click(await screen.findByRole('option', { name: /Reports/ }))
    await waitFor(() => expect(calls).toContain('POST /api/v1/dms'))
    expect(await screen.findByRole('textbox', { name: 'Message Reports' })).toBeInTheDocument()
  })

  it('are in the settings of the server, and say who is in charge', async () => {
    serve(ADMIN)
    renderApp('/admin/bots')
    const bots = await screen.findByRole('list', { name: 'Bots' })
    expect(within(bots).queryByText('Laptop')).not.toBeInTheDocument()
    const mine = within(bots).getByRole('listitem', { name: 'Helper' })
    expect(mine).toHaveTextContent('@helper')
    expect(mine).toHaveTextContent('You are in charge')
    expect(within(mine).getByRole('link', { name: 'Settings of Helper' })).toHaveAttribute('href', '/agents/w-2/settings')
    const other = within(bots).getByRole('listitem', { name: 'Reports' })
    expect(await within(other).findByText(/Bob is in charge/)).toBeInTheDocument()
    expect(within(other).queryByRole('link', { name: 'Settings of Reports' })).not.toBeInTheDocument()
  })

  it('may be turned off by an administrator, also one they cannot find', async () => {
    let on = true
    const { calls } = serve(ADMIN, {
      'GET /api/v1/admin/bots': json({ items: [of(agent({ id: 'w-9', name: 'Hidden', owner_id: 'u-2' }))] }),
      'GET /api/v1/bots/runs': () => json([listed({ id: 'w-9', name: 'Hidden', owner_id: 'u-2', on })]),
      'POST /api/v1/bots/runs/w-9/off': () => {
        on = false
        return new Response(null, { status: 204 })
      },
    })
    renderApp('/admin/bots')
    const hidden = await screen.findByRole('listitem', { name: 'Hidden' })
    expect(hidden).toHaveTextContent('On')
    await userEvent.click(within(hidden).getByRole('button', { name: 'More about Hidden' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Turn off…' }))
    expect(calls).not.toContain('POST /api/v1/bots/runs/w-9/off')
    await userEvent.click(within(await screen.findByRole('dialog', { name: 'Turn off Hidden?' })).getByRole('button', { name: 'Turn off' }))
    expect(await within(hidden).findByText(/^Off/)).toBeInTheDocument()
  })

  it('may be removed by an administrator, whoever is in charge', async () => {
    let there = [of(theirs, true)]
    const { calls } = serve(ADMIN, {
      'GET /api/v1/admin/bots': () => json({ items: there }),
      'DELETE /api/v1/admin/bots/w-3': () => {
        there = []
        return new Response(null, { status: 204 })
      },
    })
    renderApp('/admin/bots')
    const bot = await screen.findByRole('listitem', { name: 'Reports' })
    expect(bot).toHaveTextContent('Nobody is in charge')
    await userEvent.click(within(bot).getByRole('button', { name: 'More about Reports' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Remove…' }))
    expect(calls).not.toContain('DELETE /api/v1/admin/bots/w-3')
    await userEvent.click(within(await screen.findByRole('dialog', { name: 'Remove Reports?' })).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('There are no bots yet.')).toBeInTheDocument()
  })

  it('says that there is nowhere to run them', async () => {
    serve(ADMIN, { 'GET /api/v1/bots/runners': json([]), 'GET /api/v1/bots/runs': json([listed({ id: 'w-2', name: 'Helper', on: false, runner_id: undefined })]) })
    renderApp('/admin/bots')
    const helper = await screen.findByRole('listitem', { name: 'Helper' })
    await waitFor(() => expect(helper).toHaveTextContent('No machine to run on'))
    await userEvent.click(screen.getByRole('link', { name: 'Machines' }))
    expect(await screen.findByText('Without one, no bot can be turned on, nor any connector with code.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add a machine' })).toBeEnabled()
  })

  it('says where each runs', () => {
    const run = (over: Partial<ListedBot>) => listed({ id: 'w', name: 'B', ...over })
    const fresh = run({ on: false, runner_id: undefined })
    expect(sayPlace(run({}), [cellar], true)).toBe('Runs on Cellar')
    expect(sayPlace(fresh, [cellar], false)).toBe('Runs on Cellar')
    expect(sayPlace(fresh, [cellar, attic], false)).toBe('No machine chosen')
    expect(sayPlace(fresh, [], false)).toBe('No machine to run on')
    expect(sayPlace(run({ runner_id: 'm-2' }), [cellar, attic], false)).toBe('Runs on Attic, which has not connected yet')
    expect(sayPlace(run({ runner_id: 'm-2' }), [{ ...attic, seen_at: '2026-01-02T12:00:00Z' }], false)).toBe('Runs on Attic, which does not answer')
    expect(sayPlace(undefined, [cellar], true)).toBe('Runs outside Ahoy')
    expect(sayPlace(fresh, [cellar], true)).toBe('Runs outside Ahoy')
  })

  it('says how each is', () => {
    const run = (over: Partial<ListedBot>) => listed({ id: 'w', name: 'B', ...over })
    expect(stateOf(run({ state: 'building' }), false)).toBe('Preparing')
    expect(stateOf(run({ state: 'building' }), true)).toBe('On, and preparing a new version')
    expect(stateOf(run({ state: 'starting' }), false)).toBe('Starting')
    expect(stateOf(run({ state: 'failed' }), false)).toBe('It does not work')
    expect(stateOf(run({ on: false }), true)).toBe('Off')
    expect(stateOf(undefined, true)).toBe('On')
    expect(stateOf(run({ on: false, runner_id: undefined }), true)).toBe('On')
  })
})

describe('the machines of the bots', () => {
  const two = { 'GET /api/v1/bots/runners': json([cellar, attic]) }
  const menu = async (of: string, item: string) => {
    await userEvent.click(await screen.findByRole('button', { name: `More about ${of}` }))
    await userEvent.click(await screen.findByRole('menuitem', { name: item }))
  }

  it('say when what is on could use more memory than there is', () => {
    const on = listed({ id: 'a', name: 'A', memory_mb: 6000 })
    const next = listed({ id: 'b', name: 'B', memory_mb: 2048, on: false })
    expect(crowded('b', [on, next], [cellar])).toBe(
      'Cellar has 7.6 GB of memory. This may use up to 2.0 GB, and what is on there up to 5.9 GB. If they need it all at once, some of them stop.',
    )
    expect(crowded('b', [{ ...on, on: false }, next], [cellar])).toBeUndefined()
    expect(crowded('b', [{ ...on, runner_id: 'm-2' }, next], [cellar, attic])).toBeUndefined()
    expect(crowded('b', [on, { ...next, runner_id: undefined }], [cellar])).toMatch(/^Cellar has/)
  })

  it('say how they are and what they have', async () => {
    const more = [listed({ id: 'w-3', name: 'Reports', owner_id: 'u-2', on: false }), listed({ id: 'n-1', name: 'Bookings', kind: 'connector' })]
    serve(ADMIN, { ...two, 'GET /api/v1/bots/runs': json([listed({ id: 'w-2', name: 'Helper' }), ...more]) })
    renderApp('/admin/machines')
    const machines = await screen.findByRole('list', { name: 'Machines' })
    expect(await within(machines).findByText('Connected · 7.6 GB of memory · 4 CPUs')).toBeInTheDocument()
    await waitFor(() => expect(machines).toHaveTextContent('Bots: Helper, Reports (off)Connectors: Bookings'))
    expect(within(machines).getByRole('link', { name: 'Helper' })).toHaveAttribute('href', '/agents/w-2/settings')
    expect(within(machines).getByRole('link', { name: 'Bookings' })).toHaveAttribute('href', '/admin/connectors/n-1')
    expect(within(machines).queryByRole('link', { name: 'Reports' })).not.toBeInTheDocument()
    expect(within(machines).getByText('Waiting for it to connect')).toBeInTheDocument()
    expect(within(machines).getByText('Nothing runs on it')).toBeInTheDocument()
  })

  it('are added with a name, and show their key once', async () => {
    const { calls, fetch } = serve(ADMIN, { 'POST /api/v1/bots/runners': json({ ...attic, secret: 'ahr_new' }, 201) })
    renderApp('/admin/machines')
    await userEvent.click(await screen.findByRole('button', { name: 'Add a machine' }))
    const asking = await screen.findByRole('dialog', { name: 'Add a machine' })
    expect(within(asking).getByRole('button', { name: 'Add' })).toBeDisabled()
    await userEvent.type(within(asking).getByLabelText('Name'), 'Attic')
    await userEvent.click(within(asking).getByRole('button', { name: 'Add' }))
    expect(await screen.findByText(/AHOY_RUNNER_KEY=ahr_new/)).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Run this on Attic')
    expect(calls).toContain('POST /api/v1/bots/runners')
    expect(sent(fetch, 'POST')).toEqual([{ name: 'Attic' }])
  })

  it('get another key only after saying what happens', async () => {
    const { calls } = serve(ADMIN, { 'POST /api/v1/bots/runners/m-1/key': json({ ...cellar, secret: 'ahr_new' }) })
    renderApp('/admin/machines')
    await menu('Cellar', 'Change its key…')
    const asking = await screen.findByRole('dialog', { name: 'Change the key of Cellar?' })
    expect(asking).toHaveTextContent('stops working at once')
    expect(calls).not.toContain('POST /api/v1/bots/runners/m-1/key')
    await userEvent.click(within(asking).getByRole('button', { name: 'Change its key' }))
    expect(await screen.findByText(/AHOY_RUNNER_KEY=ahr_new/)).toBeInTheDocument()
  })

  it('say which bots stop when they are removed', async () => {
    const { calls } = serve(ADMIN, {
      ...two,
      'GET /api/v1/bots/runs': json([listed({ id: 'w-2', name: 'Helper' })]),
      'DELETE /api/v1/bots/runners/m-1': new Response(null, { status: 204 }),
    })
    renderApp('/admin/machines')
    await screen.findByRole('link', { name: 'Helper' })
    await menu('Cellar', 'Remove…')
    const asking = await screen.findByRole('dialog', { name: 'Remove Cellar?' })
    expect(asking).toHaveTextContent('turned off and answer nobody: Helper.')
    await userEvent.click(within(asking).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(calls).toContain('DELETE /api/v1/bots/runners/m-1'))
  })

  it('are said also while there is only one, with nothing to choose', async () => {
    serve(ADMIN, { 'GET /api/v1/bots/runs': json([listed({ id: 'w-2', name: 'Helper' })]) })
    renderApp('/admin/bots')
    const helper = await screen.findByRole('listitem', { name: 'Helper' })
    await waitFor(() => expect(helper).toHaveTextContent('On · Runs on Cellar'))
    expect(screen.getByRole('listitem', { name: 'Reports' })).toHaveTextContent('Runs outside Ahoy')
    await userEvent.click(within(helper).getByRole('button', { name: 'More about Helper' }))
    expect(screen.queryByRole('menuitem', { name: /machine/ })).not.toBeInTheDocument()
  })

  it('change for a bot after saying that its files are deleted', async () => {
    const { calls, fetch } = serve(ADMIN, {
      ...two,
      'GET /api/v1/bots/runs': json([listed({ id: 'w-2', name: 'Helper' }), listed({ id: 'w-3', name: 'Reports', on: false, state: '', runner_id: undefined })]),
      'PUT /api/v1/bots/runs/w-2/runner': new Response(null, { status: 204 }),
    })
    renderApp('/admin/bots')
    await waitFor(() => expect(screen.getByRole('listitem', { name: 'Helper' })).toHaveTextContent('On · Runs on Cellar'))
    expect(screen.getByRole('listitem', { name: 'Reports' })).toHaveTextContent('No machine chosen')
    await menu('Helper', 'Move to another machine…')
    const asking = await screen.findByRole('dialog', { name: 'Move Helper to another machine' })
    expect(asking).toHaveTextContent('Its files are not copied. What it saved in Cellar')
    const go = within(asking).getByRole('button', { name: 'Delete its files and move it' })
    expect(go).toBeDisabled()
    await userEvent.click(within(asking).getByRole('combobox', { name: 'Machine' }))
    expect(screen.queryByRole('option', { name: /Cellar/ })).not.toBeInTheDocument()
    await userEvent.click(await screen.findByRole('option', { name: /Attic/ }))
    await userEvent.click(go)
    await waitFor(() => expect(calls).toContain('PUT /api/v1/bots/runs/w-2/runner'))
    expect(sent(fetch, 'PUT')).toEqual([{ runner_id: 'm-2' }])
  })

  it('are only for administrators', async () => {
    serve(MEMBER)
    renderApp('/admin/bots')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
  })
})
