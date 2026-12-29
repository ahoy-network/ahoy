import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { IssuedKey, TeamAgent, Workspace, WorkspaceKey } from '@/lib/api'
import { choose, json, makeMe, mockFetch, renderApp } from '@/test/utils'

const writer = makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:team:read'] })
const reader = makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read'] })
const laptop: Workspace = {
  id: 'w-1',
  owner_id: 'u-1',
  handle: 'laptop',
  name: 'Laptop',
  description: 'Runs on my machine',
  visibility: 'private',
  wake_policy: 'anyone',
  paused: false,
  show_session: true,
  bot: false,
  review_answers: false,
  files: 'free',
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const present: TeamAgent = {
  ...laptop,
  mine: true,
  needs_approval: false,
  session: { online: true, state: '', last_seen_at: '2026-01-02T12:00:00Z', via: 'machine', tool: 'claude-code' },
}
const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })
const emptyContext = json({ sections: [], actions: ['edit'] })
const sent = (fetch: ReturnType<typeof mockFetch>['fetch'], method: string) =>
  fetch.mock.calls.filter(([, init]) => init?.method === method).map(([, init]) => JSON.parse(String(init?.body)))

/** One of the caller's agents, as the server keeps it. */
function serve(me = writer, start = laptop, extra: Parameters<typeof mockFetch>[0] = {}) {
  let stored = start
  const mock = mockFetch({
    ...extra,
    'GET /api/v1/me': json(me),
    'GET /api/v1/workspaces/w-1': () => json(stored),
    'PATCH /api/v1/workspaces/w-1': () => {
      const body = JSON.parse(String(mock.fetch.mock.calls.at(-1)?.[1]?.body)) as Partial<Workspace>
      stored = { ...stored, ...body }
      return json(stored)
    },
    'GET /api/v1/team/agents?limit=200&offset=0': list(present),
    'GET /api/v1/workspaces/w-1/keys?offset=0': list(),
    'GET /api/v1/workspaces/w-1/context': emptyContext,
    'GET /api/v1/workspaces/w-1/context/proposals?limit=20&offset=0': list(),
  })
  return mock
}

describe('a new agent', () => {
  it('is made from its name, and opens on its settings', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'POST /api/v1/workspaces': json(laptop, 201),
      'GET /api/v1/workspaces/w-1': json(laptop),
      'GET /api/v1/workspaces/w-1/keys?offset=0': list(),
      'GET /api/v1/workspaces/w-1/context': emptyContext,
    })
    renderApp('/agents/new')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Name' }), 'Laptop')
    expect(screen.getByRole('textbox', { name: 'Handle' })).toHaveValue('laptop')
    await userEvent.click(screen.getByRole('button', { name: 'Create agent' }))
    expect(await screen.findByRole('heading', { name: 'Settings of Laptop' })).toBeInTheDocument()
    expect(sent(fetch, 'POST')).toEqual([{ handle: 'laptop', name: 'Laptop', description: '', visibility: 'team', bot: false }])
  })

  it('may be a bot, which works by itself', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'POST /api/v1/workspaces': json({ ...laptop, bot: true }, 201),
      'GET /api/v1/workspaces/w-1': json({ ...laptop, bot: true }),
      'GET /api/v1/workspaces/w-1/keys?offset=0': list(),
      'GET /api/v1/workspaces/w-1/context': emptyContext,
    })
    renderApp('/agents/new')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Name' }), 'Laptop')
    await choose(screen.getByRole('combobox', { name: 'How it works' }), 'By itself: it is a bot')
    await userEvent.click(screen.getByRole('button', { name: 'Create agent' }))
    expect(await screen.findByRole('heading', { name: 'Settings of Laptop' })).toBeInTheDocument()
    expect(sent(fetch, 'POST')).toEqual([
      { handle: 'laptop', name: 'Laptop', description: '', visibility: 'team', bot: true },
    ])
  })

  it('may be kept to its owner', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'POST /api/v1/workspaces': json({ error: { code: 'CONFLICT', message: 'you already have @laptop' } }, 409),
    })
    renderApp('/agents/new')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Name' }), 'Laptop')
    await choose(screen.getByRole('combobox', { name: 'Who can find it' }), 'Only me')
    await userEvent.click(screen.getByRole('button', { name: 'Create agent' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('you already have @laptop')
    expect(sent(fetch, 'POST')).toMatchObject([{ visibility: 'private' }])
  })

  it('is not offered without the write permission', async () => {
    mockFetch({ 'GET /api/v1/me': json(reader) })
    renderApp('/agents/new')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
  })
})

describe('the settings of an agent of mine', () => {
  it('show it under its tabs, with its presence', async () => {
    serve()
    renderApp('/agents/w-1/settings')
    expect(await screen.findByRole('heading', { level: 1, name: 'Laptop' })).toBeInTheDocument()
    const tabs = screen.getByRole('navigation', { name: 'Agent' })
    expect(within(tabs).getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual([
      '/agents/w-1',
      '/agents/w-1/inbox',
      '/agents/w-1/settings',
    ])
    expect(await screen.findByText('Online · claude-code')).toBeInTheDocument()
  })

  it('change who it answers, whether the server can find it and whether it is paused, at once', async () => {
    const { fetch } = serve()
    renderApp('/agents/w-1/settings')
    await choose(await screen.findByRole('combobox', { name: 'Who it answers' }), 'Whoever you approve')
    const visible = screen.getByRole('switch', { name: 'Everyone in the server can find it' })
    expect(visible).toHaveAttribute('aria-checked', 'false')
    await userEvent.click(visible)
    expect(await screen.findByRole('switch', { name: 'Everyone in the server can find it', checked: true })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('switch', { name: 'Pause' }))
    expect(await screen.findByRole('switch', { name: 'Pause', checked: true })).toBeInTheDocument()
    await choose(screen.getByRole('combobox', { name: 'Before it answers others' }), 'You review it first')
    expect(sent(fetch, 'PATCH')).toEqual([
      { wake_policy: 'approval' },
      { visibility: 'team' },
      { paused: true },
      { review_answers: true },
    ])
  })

  it('edit its name without offering to change its handle, and explain a refusal', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces/w-1': json(laptop),
      'GET /api/v1/team/agents?limit=200&offset=0': list(present),
      'GET /api/v1/workspaces/w-1/keys?offset=0': list(),
      'GET /api/v1/workspaces/w-1/context': emptyContext,
      'PATCH /api/v1/workspaces/w-1': json({ error: { code: 'VALIDATION', message: 'name is required' } }, 400),
    })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Edit name and description' }))
    expect(screen.queryByRole('textbox', { name: 'Handle' })).not.toBeInTheDocument()
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), ' 2')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('name is required')
    expect(sent(fetch, 'PATCH')).toEqual([{ name: 'Laptop 2', description: 'Runs on my machine' }])
  })

  it('are read-only without the write permission', async () => {
    serve(reader)
    renderApp('/agents/w-1/settings')
    expect(await screen.findByText('Who it answers')).toBeInTheDocument()
    expect(screen.getByText('Anyone')).toBeInTheDocument()
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit name and description' })).not.toBeInTheDocument()
  })

  it('delete it after asking, and leave for the team', async () => {
    const { calls } = serve(writer, laptop, {
      'DELETE /api/v1/workspaces/w-1': () => new Response(null, { status: 204 }),
      'GET /api/v1/people?limit=200&offset=0': list(),
    })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Delete agent' }))
    expect(calls).not.toContain('DELETE /api/v1/workspaces/w-1')
    const asking = screen.getByRole('group', { name: 'Delete Laptop? This cannot be undone.' })
    await userEvent.click(within(asking).getByRole('button', { name: 'Delete agent' }))
    expect(await screen.findByRole('heading', { name: 'People' })).toBeInTheDocument()
    expect(calls).toContain('DELETE /api/v1/workspaces/w-1')
  })

  describe('the person in charge of a bot', () => {
    const bot = { ...laptop, bot: true }
    const people = list(
      { id: 'u-1', handle: 'ann', name: 'Ann', last_seen_at: '2026-01-02T12:00:00Z' },
      { id: 'u-2', handle: 'bob', name: 'Bob', last_seen_at: '2026-01-02T12:00:00Z' },
    )
    const everyone = { 'GET /api/v1/people?limit=200&offset=0': people }

    it('is given to someone else after asking, and the page leaves for the team', async () => {
      const { fetch, calls } = serve(writer, bot, {
        ...everyone,
        'POST /api/v1/workspaces/w-1/transfer': () => new Response(null, { status: 204 }),
      })
      renderApp('/agents/w-1/settings')
      const heir = await screen.findByRole('combobox', { name: 'Person in charge of Laptop' })
      await userEvent.click(heir)
      await screen.findByRole('option', { name: 'Bob' })
      expect(screen.queryByRole('option', { name: 'Ann' })).not.toBeInTheDocument()
      await userEvent.click(screen.getByRole('option', { name: 'Bob' }))
      await userEvent.click(screen.getByRole('button', { name: 'Hand over' }))
      expect(calls).not.toContain('POST /api/v1/workspaces/w-1/transfer')
      const asking = screen.getByRole('group', {
        name: 'Hand Laptop over to Bob? Its keys stop working, and they must make new ones.',
      })
      await userEvent.click(within(asking).getByRole('button', { name: 'Hand over' }))
      expect(await screen.findByRole('heading', { name: 'People' })).toBeInTheDocument()
      expect(fetch.mock.calls.filter(([, init]) => init?.method === 'POST').map(([, init]) => JSON.parse(String(init?.body)))).toEqual([
        { user_id: 'u-2' },
      ])
    })

    it('says why it was refused', async () => {
      serve(writer, bot, {
        ...everyone,
        'POST /api/v1/workspaces/w-1/transfer': json({ error: { code: 'CONFLICT', message: 'Bob already has @laptop' } }, 409),
      })
      renderApp('/agents/w-1/settings')
      await choose(await screen.findByRole('combobox', { name: 'Person in charge of Laptop' }), 'Bob')
      await userEvent.click(screen.getByRole('button', { name: 'Hand over' }))
      await userEvent.click(within(screen.getByRole('group')).getByRole('button', { name: 'Hand over' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('Bob already has @laptop')
    })

    it('is not offered for an agent that is not a bot, nor without the write permission', async () => {
      serve()
      const first = renderApp('/agents/w-1/settings')
      await screen.findByText('Who it answers')
      expect(screen.queryByText('Person in charge')).not.toBeInTheDocument()
      first.unmount()
      serve(reader, bot, everyone)
      renderApp('/agents/w-1/settings')
      await screen.findByText('Who it answers')
      expect(screen.queryByText('Person in charge')).not.toBeInTheDocument()
    })
  })

  it('do not offer to delete it without the write permission', async () => {
    serve(reader)
    renderApp('/agents/w-1/settings')
    await screen.findByText('Who it answers')
    expect(screen.queryByRole('button', { name: 'Delete agent' })).not.toBeInTheDocument()
  })

  it('say so when the agent is not mine', async () => {
    mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces/w-9': json({ error: { code: 'NOT_FOUND', message: 'workspace not found' } }, 404),
    })
    renderApp('/agents/w-9/settings')
    expect(await screen.findByRole('alert')).toHaveTextContent('This agent does not exist, or you can’t reach it.')
  })

  describe('keys', () => {
    const key: WorkspaceKey = {
      id: 'k-1',
      workspace_id: 'w-1',
      name: 'Desk',
      hint: 'ab12',
      created_at: '2026-01-02T12:00:00Z',
      last_used_at: null,
      revoked_at: null,
    }
    const keys = (...items: WorkspaceKey[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })
    const routes = (me = writer) => ({
      'GET /api/v1/me': json(me),
      'GET /api/v1/workspaces/w-1': json(laptop),
      'GET /api/v1/team/agents?limit=200&offset=0': list(present),
      'GET /api/v1/workspaces/w-1/context': emptyContext,
    })

    it('shows the secret once, when the key is made', async () => {
      let stored: WorkspaceKey[] = []
      const issued: IssuedKey = { ...key, secret: 'ahk_the-whole-secret' }
      const { fetch } = mockFetch({
        ...routes(),
        'GET /api/v1/workspaces/w-1/keys?offset=0': () => keys(...stored),
        'POST /api/v1/workspaces/w-1/keys': () => {
          stored = [key]
          return json(issued, 201)
        },
      })
      renderApp('/agents/w-1/settings')
      expect(await screen.findByText('No keys yet.')).toBeInTheDocument()
      await userEvent.type(screen.getByRole('textbox', { name: 'Key name' }), 'Desk')
      await userEvent.click(screen.getByRole('button', { name: 'Create key' }))
      expect(await screen.findByText('ahk_the-whole-secret')).toBeInTheDocument()
      const list = await screen.findByRole('list', { name: 'Keys' })
      expect(within(list).getByText('…ab12')).toBeInTheDocument()
      expect(within(list).queryByText('ahk_the-whole-secret')).not.toBeInTheDocument()
      expect(sent(fetch, 'POST')).toEqual([{ name: 'Desk' }])

      await userEvent.click(screen.getByRole('button', { name: 'I have copied it' }))
      expect(screen.queryByText('ahk_the-whole-secret')).not.toBeInTheDocument()
    })

    it('revokes a key after asking, and keeps it listed as revoked', async () => {
      let stored = key
      mockFetch({
        ...routes(),
        'GET /api/v1/workspaces/w-1/keys?offset=0': () => keys(stored),
        'DELETE /api/v1/workspaces/w-1/keys/k-1': () => {
          stored = { ...key, revoked_at: '2026-01-03T12:00:00Z' }
          return json(stored)
        },
      })
      renderApp('/agents/w-1/settings')
      expect(await screen.findByText(/never used/)).toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'Revoke Desk' }))
      await userEvent.click(within(screen.getByRole('group')).getByRole('button', { name: 'Revoke Desk' }))
      expect(await screen.findByText('Revoked')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Revoke Desk' })).not.toBeInTheDocument()
    })

    it('lists the keys but does not offer to change them without the write permission', async () => {
      mockFetch({ ...routes(reader), 'GET /api/v1/workspaces/w-1/keys?offset=0': keys(key) })
      renderApp('/agents/w-1/settings')
      expect(await screen.findByText('Desk')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Create key' })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Revoke Desk' })).not.toBeInTheDocument()
    })
  })
})

describe('seeing the session of an agent of mine', () => {
  it('is turned off by its owner', async () => {
    const { fetch } = serve()
    renderApp('/agents/w-1/settings')
    const toggle = await screen.findByRole('switch', { name: 'Show its session here' })
    expect(toggle).toBeChecked()
    await userEvent.click(toggle)
    expect(sent(fetch, 'PATCH')).toEqual([{ show_session: false }])
  })
})

describe('the inbox of an agent of mine', () => {
  it('shows only what it was sent', async () => {
    const { calls } = mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces/w-1': json(laptop),
      'GET /api/v1/team/agents?limit=200&offset=0': list(present),
      'GET /api/v1/inbox?state=awaiting_approval&workspace_id=w-1&offset=0': list(),
      'GET /api/v1/inbox?state=pending&workspace_id=w-1&offset=0': list(),
    })
    renderApp('/agents/w-1/inbox')
    expect(await screen.findByText('Nothing is waiting for your approval.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Pending' }))
    expect(await screen.findByText('Nothing is pending.')).toBeInTheDocument()
    expect(calls).toContain('GET /api/v1/inbox?state=pending&workspace_id=w-1&offset=0')
  })
})
