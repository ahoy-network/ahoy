import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Invitation, OwnerlessRoom, Room, RoomMember } from '@/lib/api'
import { choose, json, makeMe, mockFetch, renderApp, unauthorized } from '@/test/utils'

const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })
const refused = (message: string, status = 404) => json({ error: { code: 'NOT_FOUND', message } }, status)
const manager = makeMe({ permissions: ['ahoy:room:read', 'ahoy:team:read', 'ahoy:room:write', 'ahoy:people:invite'] })

const launch: Room = {
  id: 'r-1',
  kind: 'room',
  slug: 'launch',
  name: 'Launch',
  topic: '',
  visibility: 'private',
  join_policy: 'invite',
  wake_mode: 'mention',
  context_requires_approval: false,
  default: false,
  agents_paused: false,
  role: 'admin',
  actions: ['post', 'manage'],
  people: 1,
  agents: 0,
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const link: Invitation = {
  id: 'i-1',
  kind: 'link',
  role: 'member',
  max_uses: 5,
  uses: 2,
  invited_by: 'ann',
  created_at: '2026-01-02T12:00:00Z',
  expires_at: '2026-01-09T12:00:00Z',
}

const room = (me = manager, r = launch) => ({
  'GET /api/v1/me': json(me),
  'GET /api/v1/rooms/r-1': json(r),
  'GET /api/v1/rooms/r-1/members?limit=200&offset=0': list(),
  'GET /api/v1/rooms/r-1/notices?offset=0': () => list(),
  'GET /api/v1/rooms/r-1/invitations?offset=0': list(link),
  'GET /api/v1/people?limit=200&offset=0': list(),
})

function sent(fetch: ReturnType<typeof mockFetch>['fetch'], path: string): unknown {
  return JSON.parse(fetch.mock.calls.find(([p]) => p === path)?.[1]?.body as string)
}

beforeEach(() => sessionStorage.clear())

/** Types where people are added to the channel. */
async function typeInto(text: string) {
  await userEvent.click(await screen.findByRole('button', { name: 'Add people…' }))
  await userEvent.type(screen.getByRole('combobox', { name: /^Search/ }), text)
}

describe('invitations of a room', () => {
  it('makes a link and shows it once, with the token out of reach of any server', async () => {
    const { fetch } = mockFetch({
      ...room(),
      'POST /api/v1/rooms/r-1/invitations/link': json({ ...link, id: 'i-2', token: 'a+b' }, 201),
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Create link…' }))
    const form = await screen.findByRole('form', { name: 'Invite with a link' })
    await choose(within(form).getByRole('combobox', { name: 'Role' }), 'Observer')
    await choose(within(form).getByRole('combobox', { name: 'Works for' }), '1 day')
    await userEvent.type(within(form).getByRole('spinbutton', { name: 'People who can use it' }), '5')
    await userEvent.click(within(form).getByRole('button', { name: 'Create link' }))
    expect(await screen.findByRole('textbox', { name: 'Invitation link' })).toHaveValue(
      `${window.location.origin}/invite#link=a%2Bb`,
    )
    expect(sent(fetch, '/api/v1/rooms/r-1/invitations/link')).toEqual({ role: 'observer', days: 1, max_uses: 5 })
  })

  it.each([
    ['skipped', 'tok', /Ahoy did not send an email/],
    ['sent', 'tok', /on its way/],
    ['pending', undefined, /already had an invitation/],
  ])('says what became of the email: %s', async (delivery, token, text) => {
    mockFetch({
      ...room(),
      'POST /api/v1/rooms/r-1/invitations/email': json(
        { ...link, id: 'i-2', kind: 'email', email: 'new@acme.test', token, delivery },
        201,
      ),
    })
    renderApp('/rooms/r-1/settings')
    await typeInto('New@acme.test')
    await userEvent.click(await screen.findByRole('option', { name: 'new@acme.test' }))
    await userEvent.click(screen.getByRole('button', { name: 'Invite 1' }))
    expect(await screen.findByText(text)).toBeInTheDocument()
    expect(!!screen.queryByRole('textbox', { name: 'Link for new@acme.test' })).toBe(!!token)
  })

  it('says before inviting that they join the server too, and takes several addresses', async () => {
    const { fetch } = mockFetch({
      ...room(),
      'POST /api/v1/rooms/r-1/invitations/email': () => {
        const { email } = JSON.parse(String(fetch.mock.calls.at(-1)?.[1]?.body)) as { email: string }
        return email === 'b@acme.test'
          ? json({ error: { code: 'CONFLICT', message: 'already invited' } }, 409)
          : json({ ...link, id: email, kind: 'email', email, token: 't', delivery: 'skipped' }, 201)
      },
    })
    renderApp('/rooms/r-1/settings')
    await typeInto('a@acme.test, b@acme.test')
    for (const name of ['a@acme.test', 'b@acme.test']) await userEvent.click(await screen.findByRole('option', { name }))
    expect(screen.getByText(/will join/)).toHaveTextContent('a@acme.test, b@acme.test will join Acme, as a member, and #launch')
    await userEvent.click(screen.getByRole('button', { name: 'Invite 2' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('already invited')
    expect(screen.getByRole('textbox', { name: 'Link for a@acme.test' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Invite 1' })).toBeEnabled()
  })

  it('invites as a guest, who reads the whole channel and runs none', async () => {
    const { fetch } = mockFetch({
      ...room(),
      'POST /api/v1/rooms/r-1/invitations/email': json({ ...link, id: 'i-2', kind: 'email', email: 'gus@agency.test', guest: true, token: 't', delivery: 'skipped' }, 201),
    })
    renderApp('/rooms/r-1/settings')
    await typeInto('gus@agency.test')
    await userEvent.click(await screen.findByRole('option', { name: 'gus@agency.test' }))
    await choose(screen.getByRole('combobox', { name: 'Role' }), 'Admin')
    await userEvent.click(screen.getByRole('button', { name: 'Guest, only in #launch' }))
    expect(screen.getByText(/will join/)).toHaveTextContent(/as a guest, and #launch.*everything said in this channel, also from before/)
    expect(screen.getByRole('combobox', { name: 'Role' })).toHaveTextContent('Member')
    await userEvent.click(screen.getByRole('button', { name: 'Invite 1' }))
    await screen.findByRole('textbox', { name: 'Link for gus@agency.test' })
    expect(sent(fetch, '/api/v1/rooms/r-1/invitations/email')).toEqual({ email: 'gus@agency.test', role: 'member', guest: true })
  })

  it('finds by email who is in the server, without inviting them', async () => {
    const cat = { id: 'u-3', handle: 'cat', name: 'Cat', email: 'cat@acme.test', last_seen_at: '', title: '', status: '', location: '', timezone: '', about: '' }
    mockFetch({ ...room(), 'GET /api/v1/people?limit=200&offset=0': list(cat) })
    renderApp('/rooms/r-1/settings')
    await typeInto('CAT@acme.test')
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([expect.stringContaining('Cat@cat')])
  })

  it('gives another link for one by email', async () => {
    mockFetch({
      ...room(),
      'GET /api/v1/rooms/r-1/invitations?offset=0': () => list(link, { ...link, id: 'i-2', kind: 'email', email: 'new@acme.test' }),
      'POST /api/v1/rooms/r-1/invitations/i-2/renew': json({ ...link, id: 'i-2', kind: 'email', email: 'new@acme.test', token: 'again', delivery: 'skipped' }),
    })
    renderApp('/rooms/r-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'New link for new@acme.test' }))
    expect(await screen.findByRole('textbox', { name: 'Link for new@acme.test' })).toHaveValue(`${window.location.origin}/invite#email=again`)
    expect(screen.getByText('The earlier link no longer works.')).toBeInTheDocument()
  })

  it('lists and revokes', async () => {
    const { calls } = mockFetch({
      ...room(),
      'DELETE /api/v1/rooms/r-1/invitations/i-1': () => new Response(null, { status: 204 }),
    })
    renderApp('/rooms/r-1/settings')
    const open = await screen.findByRole('list', { name: 'Invitations' })
    expect(open).toHaveTextContent('Member · 2 of 5 uses · by @ann')
    await userEvent.click(within(open).getByRole('button', { name: 'Revoke' }))
    await userEvent.click(await within(open).findByRole('button', { name: 'Revoke' }))
    expect(calls).toContain('DELETE /api/v1/rooms/r-1/invitations/i-1')
  })

  it('shows what the role and the permissions allow', async () => {
    mockFetch(room(makeMe({ permissions: ['ahoy:room:read', 'ahoy:team:read', 'ahoy:room:write'] })))
    const { unmount } = renderApp('/rooms/r-1/settings')
    expect(await screen.findByRole('button', { name: 'Create link…' })).toBeInTheDocument()
    await typeInto('new@acme.test')
    expect(await screen.findByText(/Ask an administrator of the server/)).toBeInTheDocument()
    expect(screen.queryByRole('option')).not.toBeInTheDocument()
    unmount()

    const { calls } = mockFetch(room(manager, { ...launch, role: 'member', actions: ['post'] }))
    renderApp('/rooms/r-1/settings')
    await screen.findByRole('heading', { name: /^Members/ })
    expect(screen.queryByRole('heading', { name: 'Invitations' })).not.toBeInTheDocument()
    expect(calls).not.toContain('GET /api/v1/rooms/r-1/invitations?offset=0')
  })
})

describe('invite page', () => {
  const preview = { team: 'Acme', email: 'n***@acme.test', expires_at: '2026-01-09T12:00:00Z', password_required: true }

  it('creates the account, then signs in without the token in the address', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': unauthorized(),
      'POST /auth/invitation/preview': json(preview),
      'POST /auth/invitation/accept': () => new Response(null, { status: 204 }),
    })
    renderApp('/invite#email=tok')
    expect(await screen.findByText(/Join Acme as n\*\*\*@acme.test/)).toBeInTheDocument()
    await userEvent.type(screen.getByRole('textbox', { name: 'Your name' }), 'New')
    await userEvent.type(screen.getByLabelText('Password'), 'a long password')
    await userEvent.click(screen.getByRole('button', { name: 'Join the server' }))
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/login?next=%2Finvite')
    expect(sent(fetch, '/auth/invitation/accept')).toEqual({ token: 'tok', name: 'New', password: 'a long password' })
  })

  it('asks for no password when the person has an account', async () => {
    mockFetch({
      'GET /api/v1/me': unauthorized(),
      'POST /auth/invitation/preview': json({ ...preview, password_required: false }),
    })
    renderApp('/invite#email=tok')
    expect(await screen.findByText(/You keep the account you already have/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
  })

  it('keeps the form when the password is refused', async () => {
    mockFetch({
      'GET /api/v1/me': unauthorized(),
      'POST /auth/invitation/preview': json(preview),
      'POST /auth/invitation/accept': refused('password is too short', 400),
    })
    renderApp('/invite#email=tok')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Your name' }), 'New')
    await userEvent.type(screen.getByLabelText('Password'), 'short')
    await userEvent.click(screen.getByRole('button', { name: 'Join the server' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('password is too short')
    expect(screen.getByRole('textbox', { name: 'Your name' })).toHaveValue('New')
  })

  it('offers to sign in when it no longer works', async () => {
    mockFetch({
      'GET /api/v1/me': unauthorized(),
      'POST /auth/invitation/preview': refused('this invitation is not valid'),
    })
    renderApp('/invite#email=tok')
    expect(await screen.findByRole('alert')).toHaveTextContent('this invitation is not valid')
    expect(screen.getByRole('link', { name: 'Sign in' })).toBeInTheDocument()
  })

  it('a link survives signing in, and enters the room when asked', async () => {
    const { calls } = mockFetch({ 'GET /api/v1/me': unauthorized() })
    const { unmount } = renderApp('/invite#link=tok')
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/login?next=%2Finvite')
    expect(calls).not.toContain('POST /auth/invitation/preview')
    unmount()

    const back = mockFetch({ ...room(), 'POST /api/v1/invitations/redeem': json({ ...launch, role: 'member' }) })
    renderApp('/invite')
    const enter = await screen.findByRole('button', { name: 'Enter the channel' })
    expect(back.calls).not.toContain('POST /api/v1/invitations/redeem')
    await userEvent.click(enter)
    expect(await screen.findByRole('navigation', { name: 'Main' })).toBeInTheDocument()
    expect(sent(back.fetch, '/api/v1/invitations/redeem')).toEqual({ token: 'tok' })
    expect(sessionStorage).toHaveLength(0)
  })

  it('explains an invitation meant for another account', async () => {
    mockFetch({ 'GET /api/v1/me': json(manager), 'POST /api/v1/invitations/redeem': refused('this invitation is not valid') })
    renderApp('/invite#email=tok')
    await userEvent.click(await screen.findByRole('button', { name: 'Enter the channel' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('this invitation is not valid')
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
  })

  it('says when the link is cut', async () => {
    mockFetch({ 'GET /api/v1/me': unauthorized() })
    renderApp('/invite')
    expect(await screen.findByRole('alert')).toHaveTextContent('This link is incomplete')
  })
})

describe('rooms without an owner', () => {
  const bob: RoomMember = {
    id: 'm-2',
    kind: 'person',
    user_id: 'u-2',
    handle: 'bob',
    name: 'Bob',
    role: 'member',
    effective_role: 'member',
    joined_at: '2026-01-02T12:00:00Z',
  }
  const orphan: OwnerlessRoom = {
    id: 'r-1',
    slug: 'launch',
    name: 'Launch',
    visibility: 'private',
    created_at: '2026-01-02T12:00:00Z',
    owner: { ...bob, id: 'm-1', user_id: 'u-9', handle: 'zoe', name: 'Zoe', role: 'owner' },
    people: [bob],
  }
  const admin = makeMe({ permissions: ['ahoy:admin:access', 'ahoy:room:admin'] })

  it('gives one to someone in it', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(admin),
      'GET /api/v1/admin/rooms/ownerless': json({ items: [orphan] }),
      'POST /api/v1/admin/rooms/r-1/transfer': () => new Response(null, { status: 204 }),
    })
    renderApp('/admin')
    expect(await screen.findByText('It was Zoe’s.')).toBeInTheDocument()
    await choose(screen.getByRole('combobox', { name: 'New owner of Launch' }), 'Bob')
    await userEvent.click(screen.getByRole('button', { name: 'Make owner' }))
    await userEvent.click(within(screen.getByRole('group')).getByRole('button', { name: 'Make owner' }))
    expect(sent(fetch, '/api/v1/admin/rooms/r-1/transfer')).toEqual({ member_id: 'm-2' })
  })

  it('deletes one nobody is left in', async () => {
    const { calls } = mockFetch({
      'GET /api/v1/me': json(admin),
      'GET /api/v1/admin/rooms/ownerless': json({ items: [{ ...orphan, people: [] }] }),
      'DELETE /api/v1/admin/rooms/r-1': () => new Response(null, { status: 204 }),
    })
    renderApp('/admin')
    expect(await screen.findByText('Nobody of the server is left in it.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Delete channel' }))
    await userEvent.click(within(screen.getByRole('group')).getByRole('button', { name: 'Delete channel' }))
    expect(calls).toContain('DELETE /api/v1/admin/rooms/r-1')
  })
})

describe('bots without a person in charge', () => {
  const bot = { id: 'w-7', owner_id: 'u-9', handle: 'helper', name: 'Helper', ownerless: true }
  const admin = makeMe({ permissions: ['ahoy:admin:access', 'ahoy:team:read'] })
  const people = {
    items: [
      { id: 'u-2', handle: 'bob', name: 'Bob' },
      { id: 'u-3', handle: 'cy', name: 'Cy' },
    ],
    page: { total: 2, limit: 200, offset: 0 },
  }

  it('gives one to someone in the server', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(admin),
      'GET /api/v1/admin/bots': json({ items: [bot] }),
      'GET /api/v1/bots/runs': json([]),
      'GET /api/v1/bots/runner': json({ state: 'none' }),
      'GET /api/v1/people?limit=200&offset=0': json(people),
      'POST /api/v1/admin/bots/w-7/transfer': () => new Response(null, { status: 204 }),
    })
    renderApp('/admin/bots')
    await userEvent.click(await screen.findByRole('button', { name: 'More about Helper' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Change who is in charge…' }))
    await choose(await screen.findByRole('combobox', { name: 'Person in charge of Helper' }), 'Cy')
    await userEvent.click(screen.getByRole('button', { name: 'Hand over' }))
    await userEvent.click(within(screen.getByRole('group')).getByRole('button', { name: 'Hand over' }))
    expect(sent(fetch, '/api/v1/admin/bots/w-7/transfer')).toEqual({ user_id: 'u-3' })
  })
})
