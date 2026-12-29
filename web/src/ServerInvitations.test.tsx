import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Room, ServerInvitation } from '@/lib/api'
import { greet } from '@/lib/hello'
import type * as server from '@/lib/server'
import { json, makeMe, mockFetch, renderApp, unauthorized } from '@/test/utils'

const visit = vi.hoisted(() => vi.fn())
const load = vi.hoisted(() => vi.fn())
vi.mock('@/lib/server', async (original) => ({ ...(await original<typeof server>()), visit, load }))

const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })
const done = () => new Response(null, { status: 204 })
const refused = (status: number, message: string) => json({ error: { code: 'X', message } }, status)

const room = (id: string, more: Partial<Room> = {}): Room => ({
  id,
  kind: 'room',
  slug: id,
  name: id,
  topic: '',
  visibility: 'team',
  join_policy: 'open',
  wake_mode: 'mention',
  context_requires_approval: false,
  default: false,
  agents_paused: false,
  role: '',
  actions: [],
  people: 1,
  agents: 0,
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
  ...more,
})
const open: ServerInvitation = {
  id: 'i-1',
  kind: 'email',
  state: 'open',
  email: 'new@acme.test',
  role: 'member',
  rooms: [],
  max_uses: 1,
  uses: 0,
  invited_by: 'u-2',
  created_at: '2026-01-02T12:00:00Z',
  expires_at: '2026-01-09T12:00:00Z',
}
const link: ServerInvitation = { ...open, id: 'i-2', kind: 'link', email: undefined, max_uses: 25, uses: 4 }
const proposed: ServerInvitation = { ...open, id: 'i-3', state: 'proposed', note: 'Joins sales', expires_at: undefined }

const member = ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:room:write']
const admin = [...member, 'ahoy:admin:access']

function serve(permissions: string[], more: Record<string, Response | (() => Response)> = {}, door = {}) {
  return mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions })),
    'GET /api/v1/account': json({ user: makeMe().user, teams: [makeMe().tenant], may_create: false }),
    'GET /api/v1/account/invitations': json({ items: [] }),
    'GET /api/v1/team/members': json({
      items: [
        { user_id: 'u-1', name: 'Ann', email: 'ann@acme.test', role: 'owner', manageable: false },
        { user_id: 'u-2', name: 'Bob', email: 'bob@acme.test', role: 'member', manageable: true },
      ],
    }),
    'GET /api/v1/team/door': json({ policy: 'approval', paused: false, ...door }),
    'GET /api/v1/team/invitations': json({ items: [] }),
    'GET /api/v1/rooms?joined=true&limit=200&offset=0': list(
      room('general', { default: true }),
      room('secret', { visibility: 'private', join_policy: 'invite' }),
    ),
    'GET /api/v1/rooms?joined=false&limit=200&offset=0': list(room('sales')),
    ...more,
  })
}

const bodies = (fetch: ReturnType<typeof mockFetch>['fetch'], method: string, path: string) =>
  fetch.mock.calls
    .filter(([url, init]) => url === path && init?.method === method)
    .map(([, init]) => (init?.body ? JSON.parse(init.body as string) : undefined))

beforeEach(() => {
  visit.mockReset()
  load.mockReset()
  sessionStorage.clear()
})

describe('inviting people to the server', () => {
  const start = async () => {
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Acme' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Invite people…' }))
    return screen.getByRole('dialog', { name: 'Invite people to Acme' })
  }

  it('by email gives each address its link, and keeps the wrong ones to correct them', async () => {
    let answers = 0
    const { fetch } = serve(admin, {
      'POST /api/v1/team/invitations/email': () =>
        answers++ === 0
          ? json({ ...open, email: 'a@acme.test', token: 'a+b', delivery: 'skipped' }, 201)
          : refused(409, 'already invited'),
    })
    const dialog = await start()
    await userEvent.type(
      within(dialog).getByRole('textbox', { name: 'Emails' }),
      'A@acme.test, b@acme.test; a@acme.test',
    )
    expect(await within(dialog).findByRole('button', { name: '#general' })).toBeDisabled()
    expect(within(dialog).queryByRole('button', { name: '#secret' })).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: '#sales' }))
    await userEvent.selectOptions(within(dialog).getByRole('combobox', { name: 'Role' }), 'admin')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Invite' }))
    expect(await within(dialog).findByRole('textbox', { name: 'Link for a@acme.test' })).toHaveValue(
      `${window.location.origin}/invite#server=a%2Bb`,
    )
    expect(within(dialog).getByRole('alert')).toHaveTextContent('already invited')
    expect(within(dialog).getByRole('textbox', { name: 'Emails' })).toHaveValue('b@acme.test')
    expect(bodies(fetch, 'POST', '/api/v1/team/invitations/email')).toEqual([
      { email: 'a@acme.test', role: 'admin', rooms: ['sales'], note: '' },
      { email: 'b@acme.test', role: 'admin', rooms: ['sales'], note: '' },
    ])
  })

  it('with a link', async () => {
    const { fetch } = serve(admin, { 'POST /api/v1/team/invitations/link': json({ ...link, token: 'tok' }, 201) })
    const dialog = await start()
    await userEvent.click(within(dialog).getByRole('button', { name: 'With a link' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create link' }))
    expect(await within(dialog).findByRole('textbox', { name: 'Invitation link' })).toHaveValue(
      `${window.location.origin}/invite#join=tok`,
    )
    expect(bodies(fetch, 'POST', '/api/v1/team/invitations/link')).toEqual([{ days: 7, max_uses: 25, rooms: [] }])
  })

  it('is a proposal of a member, who sees what became of it', async () => {
    const { fetch } = serve(member, {
      'GET /api/v1/team/invitations': json({
        items: [
          { ...open, id: 'i-9', email: 'old@acme.test', state: 'declined', invited_by: 'u-1' },
          { ...proposed, id: 'i-8', invited_by: 'u-1' },
        ],
      }),
      'POST /api/v1/team/invitations/email': json(proposed, 201),
    })
    const dialog = await start()
    expect(within(dialog).queryByRole('button', { name: 'With a link' })).not.toBeInTheDocument()
    expect(within(dialog).queryByRole('combobox', { name: 'Role' })).not.toBeInTheDocument()
    expect(await within(dialog).findByText('An administrator declined it')).toBeInTheDocument()
    expect(within(dialog).getByText('Waits for an administrator')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Waiting for you/ })).not.toBeInTheDocument()
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Emails' }), 'new@acme.test')
    await userEvent.type(within(dialog).getByRole('textbox', { name: /Note/ }), 'Joins sales')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Ask to invite' }))
    expect(await within(dialog).findByText(/An administrator will decide/)).toBeInTheDocument()
    expect(bodies(fetch, 'POST', '/api/v1/team/invitations/email')).toEqual([
      { email: 'new@acme.test', role: 'member', rooms: [], note: 'Joins sales' },
    ])
  })

  it('is not offered where only administrators do', async () => {
    serve(member, {}, { policy: 'admins' })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Acme' }))
    await screen.findByText(/2 people/)
    expect(screen.queryByRole('menuitem', { name: 'Invite people…' })).not.toBeInTheDocument()
  })

  it('waits while it is paused, until an administrator turns it on', async () => {
    const { fetch } = serve(admin, { 'PUT /api/v1/team/door': done }, { policy: 'everyone', paused: true })
    const dialog = await start()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Turn invitations on' }))
    await waitFor(() =>
      expect(bodies(fetch, 'PUT', '/api/v1/team/door')).toEqual([{ policy: 'everyone', paused: false }]),
    )
  })
})

describe('the invitations of the server', () => {
  it('are ruled, renewed and revoked by an administrator', async () => {
    const { fetch, calls } = serve(admin, {
      'GET /api/v1/team/invitations': json({ items: [open, link] }),
      'PUT /api/v1/team/door': done,
      'PUT /api/v1/admin/rooms/sales/default': done,
      'POST /api/v1/team/invitations/i-1/renew': json({ ...open, token: 'again', delivery: 'sent' }),
      'DELETE /api/v1/team/invitations/i-2': done,
    })
    renderApp('/admin/invitations')
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Who can invite' }), 'admins')
    await userEvent.click(screen.getByRole('switch', { name: 'Pause invitations' }))
    await waitFor(() =>
      expect(bodies(fetch, 'PUT', '/api/v1/team/door')).toEqual([
        { policy: 'admins', paused: false },
        { policy: 'admins', paused: true },
      ]),
    )
    const starts = await screen.findByRole('group', { name: 'Channels where everyone starts' })
    expect(within(starts).getByRole('button', { name: '#general' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(starts).queryByRole('button', { name: '#secret' })).not.toBeInTheDocument()
    await userEvent.click(within(starts).getByRole('button', { name: '#sales' }))
    expect(bodies(fetch, 'PUT', '/api/v1/admin/rooms/sales/default')).toEqual([{ default: true }])

    const email = screen.getByRole('listitem', { name: 'new@acme.test' })
    expect(email).toHaveTextContent(/Member · until .* · by Bob/)
    await userEvent.click(within(email).getByRole('button', { name: 'New link' }))
    expect(await within(email).findByRole('textbox')).toHaveValue(`${window.location.origin}/invite#server=again`)
    const other = screen.getByRole('listitem', { name: 'Link' })
    expect(other).toHaveTextContent('4 of 25 used')
    await userEvent.click(within(other).getByRole('button', { name: 'Revoke' }))
    await userEvent.click(within(other).getByRole('button', { name: 'Revoke' }))
    await waitFor(() => expect(calls).toContain('DELETE /api/v1/team/invitations/i-2'))
  })

  it('that members propose wait for an administrator', async () => {
    const { fetch } = serve(admin, {
      'GET /api/v1/team/invitations': json({ items: [proposed, open] }),
      'POST /api/v1/team/invitations/i-3/decision': json({
        ...proposed,
        state: 'open',
        token: 'tok',
        delivery: 'skipped',
      }),
    })
    renderApp('/waiting')
    const ask = await screen.findByRole('article', { name: 'Invite new@acme.test' })
    await waitFor(() => expect(ask).toHaveTextContent('Bob wants to invite new@acme.test to the server'))
    expect(ask).toHaveTextContent('Joins sales')
    await userEvent.click(within(ask).getByRole('button', { name: 'Invite' }))
    expect(await screen.findByRole('textbox', { name: 'Link for new@acme.test' })).toHaveValue(
      `${window.location.origin}/invite#server=tok`,
    )
    expect(bodies(fetch, 'POST', '/api/v1/team/invitations/i-3/decision')).toEqual([{ approve: true }])
  })
})

describe('invitations from other servers', () => {
  const received = {
    id: 'x-1',
    team: 'Labs',
    inviter: 'Cat',
    logo: 'data:image/png;base64,AA==',
    expires_at: '2026-01-09T12:00:00Z',
  }
  const start = async () => {
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Acme, you have an invitation' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: /Create or join a server/ }))
    return screen.getByRole('dialog', { name: 'Another server' })
  }

  it.each([
    ['Join', true],
    ['Decline', false],
  ])('are answered: %s', async (name, accept) => {
    const { fetch } = serve(member, {
      'GET /api/v1/account/invitations': json({ items: [received] }),
      'POST /api/v1/account/invitations/x-1': json({ id: 't-2', name: 'Labs', slug: 'labs' }),
    })
    const dialog = await start()
    expect(within(dialog).getByRole('listitem', { name: 'Labs' })).toHaveTextContent('Cat invites you')
    await userEvent.click(within(dialog).getByRole('button', { name }))
    await waitFor(() => expect(bodies(fetch, 'POST', '/api/v1/account/invitations/x-1')).toEqual([{ accept }]))
    if (accept) await waitFor(() => expect(visit).toHaveBeenCalledWith('labs'))
    else expect(visit).not.toHaveBeenCalled()
  })

  it('open from a pasted link, always in this site', async () => {
    serve(member)
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Acme' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: /Create or join a server/ }))
    const box = screen.getByRole('textbox', { name: 'Join with a link' })
    await userEvent.type(box, 'https://evil.test/')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(screen.getByText(/This is not an invitation link/)).toBeInTheDocument()
    expect(load).not.toHaveBeenCalled()
    await userEvent.type(box, 'invite#join=a%2Bb')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(load).toHaveBeenCalledWith('/invite#join=a%2Bb')
  })
})

describe('the page of an invitation to a server', () => {
  const preview = { team: 'Labs', slug: 'labs', inviter: 'Cat', expires_at: '2026-01-09T12:00:00Z', sign_up: false }

  it('joins with one click whoever has an account', async () => {
    const { fetch } = serve(member, {
      'POST /auth/invitation/link/preview': json(preview),
      'POST /api/v1/account/join': json({ id: 't-2', name: 'Labs', slug: 'labs' }),
    })
    renderApp('/invite#join=tok')
    expect(await screen.findByText('Join Labs')).toBeInTheDocument()
    expect(screen.getByText('Cat invites you.')).toBeInTheDocument()
    expect(await screen.findByText('You join as ann@acme.test.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Join the server' }))
    await waitFor(() => expect(visit).toHaveBeenCalledWith('labs'))
    expect(bodies(fetch, 'POST', '/api/v1/account/join')).toEqual([{ token: 'tok' }])
    expect(sessionStorage.getItem('ahoy.invite')).toBeNull()
  })

  it('opens the server of whoever is in it already', async () => {
    serve(member, { 'POST /auth/invitation/link/preview': json({ ...preview, team: 'Acme', slug: 'acme' }) })
    renderApp('/invite#join=tok')
    expect(await screen.findByRole('link', { name: 'Open Acme' })).toHaveAttribute('href', '/s/acme')
  })

  it.each([
    [true, /We sent an email to new@labs.test/],
    [false, /Ask Cat to invite your email address/],
  ])('helps whoever has no account, where it can send email: %s', async (sign_up, text) => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': unauthorized(),
      'POST /auth/invitation/link/preview': json({ ...preview, sign_up }),
      'POST /auth/invitation/link/signup': done,
    })
    renderApp('/invite#join=tok')
    expect(await screen.findByRole('link', { name: 'Sign in to join' })).toHaveAttribute(
      'href',
      '/auth/login?next=%2Finvite',
    )
    expect(sessionStorage.getItem('ahoy.invite')).toBe('join=tok')
    if (sign_up) {
      await userEvent.type(screen.getByRole('textbox', { name: /Your email/ }), 'new@labs.test')
      await userEvent.click(screen.getByRole('button', { name: 'Create an account' }))
      await waitFor(() =>
        expect(bodies(fetch, 'POST', '/auth/invitation/link/signup')).toEqual([
          { token: 'tok', email: 'new@labs.test' },
        ]),
      )
    }
    expect(await screen.findByText(text)).toBeInTheDocument()
  })

  it('says why a link cannot be used', async () => {
    serve(member, { 'POST /auth/invitation/link/preview': refused(422, 'invitations to this server are paused') })
    renderApp('/invite#join=tok')
    expect(await screen.findByRole('alert')).toHaveTextContent('invitations to this server are paused')
    expect(screen.getByRole('link', { name: 'Go to Ahoy' })).toHaveAttribute('href', '/')
  })

  it('creates the account of an invited email, which then signs in to that server', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': unauthorized(),
      'POST /auth/invitation/preview': json({ ...preview, email: 'n***@labs.test', password_required: true }),
      'POST /auth/invitation/accept': done,
    })
    renderApp('/invite#server=tok')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Your name' }), 'New')
    await userEvent.type(screen.getByLabelText('Password'), 'a long password')
    await userEvent.click(screen.getByRole('button', { name: 'Join the server' }))
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/login?next=%2Fs%2Flabs')
    expect(bodies(fetch, 'POST', '/auth/invitation/accept')).toEqual([
      { token: 'tok', name: 'New', password: 'a long password' },
    ])
  })
})

describe('the first page of a server', () => {
  it('tells whoever joined what to do first, until they close it', async () => {
    greet('acme', 'joined')
    serve(member)
    const { unmount } = renderApp('/team')
    const hello = await screen.findByRole('region', { name: 'Welcome' })
    expect(hello).toHaveTextContent('You are in Acme')
    expect(within(hello).getByRole('link', { name: 'Edit…' })).toHaveAttribute('href', '/me')
    await userEvent.click(within(hello).getByRole('button', { name: 'Connect…' }))
    expect(
      within(screen.getByRole('dialog', { name: 'Connect this computer' })).getByRole('textbox', { name: 'Command' }),
    ).toHaveValue(`curl -fsSL ${window.location.origin}/install.sh | sh`)
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Close' }))
    await userEvent.click(within(hello).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('region', { name: 'Welcome' })).not.toBeInTheDocument()
    unmount()
    renderApp('/team')
    await screen.findByRole('heading', { name: 'People' })
    expect(screen.queryByRole('region', { name: 'Welcome' })).not.toBeInTheDocument()
  })

  it('says nothing about another server', async () => {
    greet('labs', 'new')
    serve(admin)
    renderApp('/team')
    await screen.findByRole('heading', { name: 'People' })
    expect(screen.queryByRole('region', { name: 'Welcome' })).not.toBeInTheDocument()
  })
})
