import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Room } from '@/lib/api'
import type * as server from '@/lib/server'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const visit = vi.hoisted(() => vi.fn())
vi.mock('@/lib/server', async (original) => ({ ...(await original<typeof server>()), visit }))

const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })
const guest = makeMe({
  permissions: ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:room:write', 'ahoy:message:send'],
})
const project: Room = {
  id: 'r-1', kind: 'room', slug: 'project', name: 'Project', topic: '', visibility: 'private', join_policy: 'invite',
  wake_mode: 'mention', context_requires_approval: false, default: false, agents_paused: false, role: 'member',
  actions: ['post', 'add_agents'], people: 2, agents: 0, guests: 1, created_at: '2026-01-02T12:00:00Z', updated_at: '2026-01-02T12:00:00Z',
}
const done = () => new Response(null, { status: 204 })

function serve(rooms: Room[], more = {}) {
  return mockFetch({
    'GET /api/v1/me': json(guest),
    'GET /api/v1/rooms?joined=true&offset=0': list(...rooms),
    'GET /api/v1/rooms?joined=true&limit=200&offset=0': list(...rooms),
    'GET /api/v1/rooms/r-1': json(project),
    'GET /api/v1/rooms/r-1/members?limit=200&offset=0': list(
      { id: 'm-1', kind: 'person', user_id: 'u-1', handle: 'gus', name: 'Gus', role: 'member', effective_role: 'member', guest: true, joined_at: '' },
      { id: 'm-2', kind: 'person', user_id: 'u-2', handle: 'ann', name: 'Ann', role: 'owner', effective_role: 'owner', joined_at: '' },
    ),
    ...more,
  })
}

describe('a guest', () => {
  it('is offered nothing of the server, nor asks for it', async () => {
    const { calls } = serve([project])
    renderApp('/rooms')
    expect(await screen.findByRole('list', { name: 'Your channels' })).toHaveTextContent('Project')
    expect(screen.queryByRole('heading', { name: 'Other channels in the server' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New channel' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Find or create a channel' })).not.toBeInTheDocument()
    expect(calls.filter((c) => c.includes('/team/members') || c.includes('/team/door') || c.includes('/team/invitations'))).toEqual([])
  })

  it('is not asked who finds their new agent: only their channels do', async () => {
    serve([project])
    renderApp('/agents/new')
    expect(await screen.findByRole('textbox', { name: 'Name' })).toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Who can find it' })).not.toBeInTheDocument()
  })

  it('is called one where they are', async () => {
    serve([project])
    renderApp('/rooms/r-1/settings')
    const members = await screen.findByRole('list', { name: 'Members' })
    expect(within(within(members).getByRole('listitem', { name: 'Gus' })).getByText('Guest')).toBeInTheDocument()
    expect(within(within(members).getByRole('listitem', { name: 'Ann' })).queryByText('Guest')).not.toBeInTheDocument()
    expect(screen.getByText(/2 people \(1 guest\)/)).toBeInTheDocument()
  })

  it('is told that leaving their only channel is leaving the server', async () => {
    const { calls } = serve([project], { 'POST /api/v1/rooms/r-1/leave': done })
    renderApp('/rooms/r-1/settings')
    expect(await screen.findByText('It is your only channel, so you also leave the server.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Leave channel' }))
    expect(await screen.findByText(/Leave the channel and the server/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Leave channel' }))
    await waitFor(() => expect(visit).toHaveBeenCalled())
    expect(calls).toContain('POST /api/v1/rooms/r-1/leave')
  })

  it('leaves the server without seeing who else is in it', async () => {
    serve([project, { ...project, id: 'r-2', slug: 'other' }], { 'POST /api/v1/team/leave': done })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Acme' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: /Leave/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Leave server' }))
    await waitFor(() => expect(visit).toHaveBeenCalled())
  })
})
