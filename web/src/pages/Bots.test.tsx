import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { ListedBot, ServerBot, TeamAgent } from '@/lib/api'
import { stateOf } from '@/lib/bots'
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
const listed = (over: Partial<ListedBot> & Pick<ListedBot, 'id' | 'name'>): ListedBot => ({ owner_id: 'u-1', on: true, state: 'running', ...over })
const of = (a: TeamAgent, ownerless = false): ServerBot => ({ id: a.id, owner_id: a.owner_id, handle: a.handle, name: a.name, ownerless })
const online = { state: 'online', memory_mb: 7755, cpus: 4 }

function serve(permissions: string[], more: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions })),
    'GET /api/v1/team/agents?limit=200&offset=0': json({ items: [laptop, helper, theirs], page: { total: 3, limit: 200, offset: 0 } }),
    'GET /api/v1/people?limit=200&offset=0': people,
    'GET /api/v1/bots/runner': json(online),
    'GET /api/v1/bots/runs': json([]),
    'GET /api/v1/admin/bots': json({ items: [of(helper), of(theirs)] }),
    ...more,
  })
}

describe('the bots of the server', () => {
  it('are beside for whoever may write to them, apart from the agents of people', async () => {
    const { calls } = serve(MEMBER, { 'POST /api/v1/dms': json({ id: 'd-9', kind: 'dm', name: '', with: [] }, 201) })
    renderApp('/team')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    const bots = await within(nav).findByRole('region', { name: 'Bots' })
    expect(within(bots).getByRole('link', { name: /Helper/ })).toHaveAttribute('href', '/agents/w-2')
    expect(within(bots).queryByText('Laptop')).not.toBeInTheDocument()
    expect(within(within(nav).getByRole('region', { name: 'Your agents' })).queryByText('Helper')).not.toBeInTheDocument()

    // What only an administrator may do is neither offered nor asked for.
    expect(within(nav).queryByRole('link', { name: 'New bot' })).not.toBeInTheDocument()
    expect(calls.filter((c) => c.includes('/bots/') || c.includes('/admin/'))).toEqual([])

    await userEvent.click(within(bots).getByRole('button', { name: /Reports/ }))
    await waitFor(() => expect(calls).toContain('POST /api/v1/dms'))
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

  it('say to an administrator that they have nowhere to run', async () => {
    serve(ADMIN, { 'GET /api/v1/bots/runner': json({ state: 'none' }) })
    renderApp('/admin/bots')
    expect(await screen.findByText('Without one, no bot can be turned on.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add a machine' })).toBeEnabled()
  })

  it('says how each is', () => {
    const run = (over: Partial<ListedBot>) => listed({ id: 'w', name: 'B', ...over })
    expect(stateOf(run({ state: 'building' }), false)).toBe('Preparing')
    expect(stateOf(run({ state: 'building' }), true)).toBe('On, and preparing a new version')
    expect(stateOf(run({ state: 'starting' }), false)).toBe('Starting')
    expect(stateOf(run({ state: 'failed' }), false)).toBe('It does not work')
    expect(stateOf(run({ on: false }), true)).toBe('Off')
    expect(stateOf(undefined, true)).toBe('On')
  })
})

describe('the machine of the bots', () => {
  it('gives another key only after saying what happens', async () => {
    const { calls } = serve(ADMIN, { 'PUT /api/v1/bots/runner': json({ ...online, secret: 'ahr_new' }) })
    renderApp('/admin/bots')
    expect(await screen.findByText('7.6 GB of memory · 4 CPUs')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More about the machine' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Change its key…' }))
    const asking = await screen.findByRole('dialog', { name: 'Change the key of the machine?' })
    expect(asking).toHaveTextContent('stops working at once')
    expect(calls).not.toContain('PUT /api/v1/bots/runner')
    await userEvent.click(within(asking).getByRole('button', { name: 'Change its key' }))
    expect(await screen.findByText(/AHOY_RUNNER_KEY=ahr_new/)).toBeInTheDocument()
  })

  it('is only for administrators', async () => {
    serve(MEMBER)
    renderApp('/admin/bots')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
  })
})
