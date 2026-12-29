import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { ListedBot, TeamAgent } from '@/lib/api'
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
    { id: 'u-1', handle: 'ann', name: 'Ann' },
    { id: 'u-2', handle: 'bob', name: 'Bob' },
  ],
  page: { total: 2, limit: 200, offset: 0 },
})
const listed = (over: Partial<ListedBot> & Pick<ListedBot, 'id' | 'name'>): ListedBot => ({ owner_id: 'u-1', on: true, state: 'running', ...over })
const online = { state: 'online', memory_mb: 7755, cpus: 4 }

function serve(permissions: string[], more: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions })),
    'GET /api/v1/team/agents?limit=200&offset=0': json({ items: [laptop, helper, theirs], page: { total: 3, limit: 200, offset: 0 } }),
    'GET /api/v1/people?limit=200&offset=0': people,
    'GET /api/v1/bots/runner': json(online),
    'GET /api/v1/bots/runs': json([]),
    'GET /api/v1/admin/bots/ownerless': json({ items: [] }),
    ...more,
  })
}

describe('the bots of the server', () => {
  it('are apart from the agents of people, and say who is in charge', async () => {
    const { calls } = serve(MEMBER)
    renderApp('/bots')
    const bots = await screen.findByRole('list', { name: 'Bots' })
    expect(within(bots).queryByText('Laptop')).not.toBeInTheDocument()
    const mine = within(bots).getByRole('listitem', { name: 'Helper' })
    expect(mine).toHaveTextContent('@helper')
    expect(mine).toHaveTextContent('You are in charge')
    expect(within(mine).getByRole('link', { name: 'Settings of Helper' })).toHaveAttribute('href', '/agents/w-2/settings')
    const other = within(bots).getByRole('listitem', { name: 'Reports' })
    expect(await within(other).findByText(/Bob is in charge/)).toBeInTheDocument()
    expect(within(other).queryByRole('link', { name: 'Settings of Reports' })).not.toBeInTheDocument()
    expect(within(other).getByRole('button', { name: 'Message Reports' })).toBeInTheDocument()

    const nav = screen.getByRole('navigation', { name: 'Main' })
    expect(within(within(nav).getByRole('region', { name: 'Your agents' })).queryByText('Helper')).not.toBeInTheDocument()
    expect(within(within(nav).getByRole('region', { name: 'Your bots' })).getByText('Helper')).toBeInTheDocument()

    // What only an administrator may do is neither offered nor asked for.
    expect(screen.queryByRole('link', { name: 'New bot' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Machine' })).not.toBeInTheDocument()
    expect(calls.filter((c) => c.includes('/bots/') || c.includes('/admin/'))).toEqual([])
  })

  it('may be turned off by an administrator, also one they cannot find', async () => {
    let on = true
    const { calls } = serve(ADMIN, {
      'GET /api/v1/bots/runs': () => json([listed({ id: 'w-9', name: 'Hidden', owner_id: 'u-2', on })]),
      'POST /api/v1/bots/runs/w-9/off': () => {
        on = false
        return new Response(null, { status: 204 })
      },
    })
    renderApp('/bots')
    const hidden = await screen.findByRole('listitem', { name: 'Hidden' })
    expect(hidden).toHaveTextContent('On')
    await userEvent.click(within(hidden).getByRole('button', { name: 'More about Hidden' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Turn off…' }))
    expect(calls).not.toContain('POST /api/v1/bots/runs/w-9/off')
    await userEvent.click(within(await screen.findByRole('dialog', { name: 'Turn off Hidden?' })).getByRole('button', { name: 'Turn off' }))
    expect(await within(hidden).findByText(/^Off/)).toBeInTheDocument()
  })

  it('say to an administrator that they have nowhere to run', async () => {
    serve(ADMIN, { 'GET /api/v1/bots/runner': json({ state: 'none' }) })
    renderApp('/bots')
    expect(await screen.findByRole('link', { name: 'Add a machine' })).toHaveAttribute('href', '/bots/machine')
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
    renderApp('/bots/machine')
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
    renderApp('/bots/machine')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
  })
})
