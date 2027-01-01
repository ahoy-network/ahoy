import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type * as server from '@/lib/server'
import { FakeEventSource } from '@/test/eventSource'
import { choose, json, makeMe, mockFetch, renderApp } from '@/test/utils'

const visit = vi.hoisted(() => vi.fn())
vi.mock('@/lib/server', async (original) => ({ ...(await original<typeof server>()), visit }))

const acme = { id: 't-1', name: 'Acme', slug: 'acme' }
const labs = { id: 't-2', name: 'Labs', slug: 'labs' }
const done = () => new Response(null, { status: 204 })

const ann = { user_id: 'u-1', name: 'Ann', email: 'ann@acme.test', role: 'owner', manageable: false }
const bob = { user_id: 'u-2', name: 'Bob', email: 'bob@acme.test', role: 'member', manageable: true }
const cat = { user_id: 'u-3', name: 'Cat', email: 'cat@acme.test', role: 'admin', manageable: false }

function serve({ teams = [acme], mayCreate = true, members = [ann, bob, cat], more = {} } = {}) {
  const permissions = ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:admin:access']
  return mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions })),
    'GET /api/v1/account': json({ user: makeMe().user, teams, may_create: mayCreate }),
    'GET /api/v1/account/teams': json({ items: [{ id: 't-1', pending: 2 }, { id: 't-2', pending: 5, logo: 'v7' }] }),
    'GET /api/v1/team/members': json({ items: members }),
    ...more,
  })
}

const bodies = (fetch: ReturnType<typeof mockFetch>['fetch'], method: string, path: string) =>
  fetch.mock.calls
    .filter(([url, init]) => url === path && init?.method === method)
    .map(([, init]) => (init?.body ? JSON.parse(init.body as string) : undefined))

const openMenu = async () => {
  await userEvent.click(await screen.findByRole('button', { name: 'Acme' }))
  return screen.findByRole('menu', { name: 'Server' })
}

beforeEach(() => visit.mockReset())

describe('the servers of someone', () => {
  it('are on the left when there are several, with a dot where something waits', async () => {
    serve({ teams: [acme, labs] })
    renderApp('/me')
    const rail = await screen.findByRole('navigation', { name: 'Servers' })
    expect(within(rail).getByRole('link', { name: 'Acme' })).toHaveAttribute('aria-current', 'page')
    const other = await within(rail).findByRole('link', { name: 'Labs, something waits for you' })
    expect(other).toHaveAttribute('href', '/s/labs')
    expect(other.querySelector('img')).toHaveAttribute('src', '/api/v1/s/labs/pictures/team/t-2?v=v7')
    const menu = await openMenu()
    expect(within(menu).getByRole('menuitem', { name: /Labs 5 waiting for you/ })).toHaveAttribute('href', '/s/labs')
  })

  it('need no rail nor a second question when there is one', async () => {
    const { calls } = serve({ mayCreate: false })
    renderApp('/me')
    const menu = await openMenu()
    expect(await within(menu).findByText(/3 people · Owner/)).toBeInTheDocument()
    await userEvent.click(within(menu).getByRole('menuitem', { name: 'Create or join a server…' }))
    const dialog = screen.getByRole('dialog', { name: 'Another server' })
    expect(within(dialog).getByRole('textbox', { name: 'Join with a link' })).toBeInTheDocument()
    expect(within(dialog).queryByRole('textbox', { name: 'Create a server' })).not.toBeInTheDocument()
    expect(screen.queryByRole('navigation', { name: 'Servers' })).not.toBeInTheDocument()
    expect(calls).not.toContain('GET /api/v1/account/teams')
  })

  it('grow with a new one, which opens', async () => {
    const { fetch } = serve({ more: { 'POST /api/v1/account/teams': json(labs, 201) } })
    renderApp('/me')
    const menu = await openMenu()
    await userEvent.click(await within(menu).findByRole('menuitem', { name: 'Create or join a server…' }))
    const dialog = screen.getByRole('dialog', { name: 'Another server' })
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Create a server' }), 'Métrica Labs')
    expect(within(dialog).getByText(/\/s\/metrica-labs,/)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(visit).toHaveBeenCalledWith('labs'))
    expect(bodies(fetch, 'POST', '/api/v1/account/teams')).toEqual([{ name: 'Métrica Labs' }])
  })
})

describe('leaving the server', () => {
  const leave = async (options: Parameters<typeof serve>[0], title: string) => {
    const { fetch } = serve({ ...options, more: { 'POST /api/v1/team/leave': done } })
    renderApp('/me')
    await userEvent.click(within(await openMenu()).getByRole('menuitem', { name: 'Leave the server…' }))
    return { fetch, dialog: await screen.findByRole('dialog', { name: title }) }
  }
  const sent = (fetch: ReturnType<typeof mockFetch>['fetch']) => bodies(fetch, 'POST', '/api/v1/team/leave')

  it('takes one answer', async () => {
    const { fetch, dialog } = await leave({ members: [{ ...ann, role: 'member' }, { ...bob, role: 'owner' }] }, 'Leave Acme')
    expect(within(dialog).queryByRole('combobox')).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Leave server' }))
    await waitFor(() => expect(visit).toHaveBeenCalledWith())
    expect(sent(fetch)).toEqual([{}])
  })

  it('asks the owner who takes over', async () => {
    const { fetch, dialog } = await leave({}, 'Leave Acme')
    await choose(await within(dialog).findByRole('combobox', { name: 'You are the owner. Who takes over?' }), 'Cat')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Hand over and leave' }))
    await waitFor(() => expect(sent(fetch)).toEqual([{ heir: 'u-3' }]))
  })

  it('deletes it with the last person', async () => {
    const { fetch, dialog } = await leave({ members: [ann] }, 'Delete Acme')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete server' }))
    await waitFor(() => expect(sent(fetch)).toEqual([{ delete: true }]))
  })
})

describe('the members of the server', () => {
  it('get another role or go, when the caller may', async () => {
    const { fetch } = serve({ more: { 'PATCH /api/v1/team/members/u-2': done, 'DELETE /api/v1/team/members/u-2': done } })
    renderApp('/admin/members')
    const list = await screen.findByRole('list', { name: 'Members' })
    const row = (name: string) => within(within(list).getByRole('listitem', { name }))
    expect(row('Ann').getByText('You')).toBeInTheDocument()
    expect(row('Cat').getByText('Admin')).toBeInTheDocument()
    expect(row('Cat').queryByRole('combobox')).not.toBeInTheDocument()

    await choose(row('Bob').getByRole('combobox', { name: 'Role of Bob' }), 'Admin')
    await waitFor(() => expect(bodies(fetch, 'PATCH', '/api/v1/team/members/u-2')).toEqual([{ role: 'admin' }]))
    await userEvent.click(row('Bob').getByRole('button', { name: 'More about Bob' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Remove from server…' }))
    const dialog = screen.getByRole('dialog', { name: 'Remove Bob' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove from the server' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(bodies(fetch, 'DELETE', '/api/v1/team/members/u-2')).toHaveLength(1)
  })

  it('show the guests apart, and ask before making someone one', async () => {
    const gus = { user_id: 'u-4', name: 'Gus', email: 'gus@agency.test', role: 'guest', manageable: true }
    const { fetch } = serve({ members: [ann, bob, cat, gus], more: { 'PATCH /api/v1/team/members/u-2': done } })
    renderApp('/admin/members')
    const names = () => screen.getAllByRole('listitem').map((i) => i.getAttribute('aria-label')).filter(Boolean)
    await screen.findByRole('list', { name: 'Members' })
    expect(names()).toEqual(['Ann', 'Bob', 'Cat', 'Gus'])
    await choose(screen.getByRole('combobox', { name: 'Role of Bob' }), 'Guest')
    const dialog = screen.getByRole('dialog', { name: 'Make Bob a guest' })
    expect(bodies(fetch, 'PATCH', '/api/v1/team/members/u-2')).toEqual([])
    await userEvent.click(within(dialog).getByRole('button', { name: 'Make guest' }))
    await waitFor(() => expect(bodies(fetch, 'PATCH', '/api/v1/team/members/u-2')).toEqual([{ role: 'guest' }]))
    await userEvent.click(screen.getByRole('button', { name: 'Guests 1' }))
    expect(names()).toEqual(['Gus'])
  })

  it('say why a change was refused', async () => {
    serve({
      more: { 'PATCH /api/v1/team/members/u-2': json({ error: { code: 'FORBIDDEN', message: 'only the owner can do this' } }, 403) },
    })
    renderApp('/admin/members')
    await choose(await screen.findByRole('combobox', { name: 'Role of Bob' }), 'Admin')
    expect(await screen.findByText('only the owner can do this')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Role of Bob' })).toHaveTextContent('Member')
  })
})

describe('the server itself', () => {
  it('is renamed by who administers it', async () => {
    const { fetch } = serve({ more: { 'PATCH /api/v1/team': done } })
    renderApp('/admin')
    const name = await screen.findByRole('textbox', { name: 'Name' })
    await userEvent.clear(name)
    await userEvent.type(name, ' Acme Labs ')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(bodies(fetch, 'PATCH', '/api/v1/team')).toEqual([{ name: 'Acme Labs' }]))
  })

  it('is asked about again when a notice says that it changed', async () => {
    const { calls } = serve()
    renderApp('/me')
    await openMenu()
    await waitFor(() => expect(FakeEventSource.opened.length).toBeGreaterThan(0))
    FakeEventSource.last.open()
    await waitFor(() => expect(calls.filter((c) => c === 'GET /api/v1/team/members')).toHaveLength(1))
    const before = calls.filter((c) => c === 'GET /api/v1/me').length
    FakeEventSource.last.say('team')
    await waitFor(() => expect(calls.filter((c) => c === 'GET /api/v1/team/members')).toHaveLength(2))
    expect(calls.filter((c) => c === 'GET /api/v1/me').length).toBe(before + 1)
  })
})

describe('who creates channels', () => {
  const person = (id: string, name: string, more = {}) => ({ id, handle: name.toLowerCase(), name, email: '', last_seen_at: null, ...more })
  const guest = person('u-4', 'Gus', { guest: true })
  const dan = { user_id: 'u-5', name: 'Dan', email: 'dan@acme.test', role: 'member', manageable: true }

  it('is everyone, the administrators, or also the people they choose', async () => {
    let rule = { who: 'everyone', people: [] as string[] }
    const { fetch } = serve({
      members: [ann, bob, cat, dan],
      more: {
        'GET /api/v1/people?limit=200&offset=0': () =>
          json({ items: [person('u-1', 'Ann'), person('u-2', 'Bob'), person('u-3', 'Cat'), guest, person('u-5', 'Dan')], page: { total: 5, limit: 200, offset: 0 } }),
        'GET /api/v1/admin/rooms/creation': () => json(rule),
        'PUT /api/v1/admin/rooms/creation': () => {
          rule = JSON.parse(String(fetch.mock.calls.at(-1)![1]!.body))
          return json(rule)
        },
      },
    })
    renderApp('/admin')
    const rules = await screen.findByRole('list', { name: 'Channels' })
    const who = within(rules).getByRole('combobox', { name: 'Who can create channels' })
    expect(who).toHaveTextContent('Everyone')
    expect(within(rules).queryByRole('button', { name: 'Choose people' })).not.toBeInTheDocument()

    await choose(who, 'Only admins')
    await waitFor(() => expect(rule).toEqual({ who: 'admins', people: [] }))
    await choose(who, 'Admins and people you choose')
    expect(await within(rules).findByText('Nobody yet, so only admins can.')).toBeInTheDocument()

    // Administrators always can and guests never, so neither is there to choose.
    await userEvent.click(within(rules).getByRole('button', { name: 'Choose people' }))
    const dialog = screen.getByRole('dialog', { name: 'Who can create channels' })
    await waitFor(() => expect(within(dialog).getAllByRole('option').map((o) => o.textContent)).toEqual([expect.stringContaining('Bob'), expect.stringContaining('Dan')]))
    await userEvent.click(within(dialog).getByRole('option', { name: /Bob/ }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    expect(await within(rules).findByText('Bob')).toBeInTheDocument()
    expect(rule).toEqual({ who: 'chosen', people: ['u-2'] })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
