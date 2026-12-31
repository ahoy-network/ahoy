import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { AgentSession, Machine, TeamAgent } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const then = '2026-01-02T12:00:00Z'
const address = 'https://ahoy.test/mcp'
const origin = window.location.origin
const desk: Machine = {
  id: 'm-1',
  name: 'Desk',
  hint: 'ab12',
  created_at: then,
  last_used_at: null,
  limited: false,
}
const machines = (...items: Machine[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })
const agent = (id: string, name: string): TeamAgent => ({
  id,
  owner_id: 'u-1',
  handle: name.toLowerCase(),
  name,
  description: '',
  paused: false,
  needs_approval: false,
  mine: true,
  session: null,
})
const team = (...items: TeamAgent[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })
const TEAM = 'GET /api/v1/team/agents?limit=200&offset=0'
const session = (workspace: string, over: Partial<AgentSession> = {}): AgentSession => ({
  workspace_id: workspace,
  tool: 'claude-code',
  online: true,
  attached_at: then,
  last_seen_at: then,
  via: 'machine',
  ...over,
})

describe('computers in Settings', () => {
  it('signs one out after asking, and it leaves the list', async () => {
    let stored = [desk]
    const { calls } = mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': () => machines(...stored),
      'DELETE /api/v1/machines/m-1': () => {
        stored = []
        return json(desk)
      },
    })
    renderApp('/connections')
    const list = await screen.findByRole('list', { name: 'Computers' })
    expect(within(list).getByText('…ab12')).toBeInTheDocument()
    expect(within(list).getByText('Never used')).toBeInTheDocument()

    await userEvent.click(within(list).getByRole('button', { name: 'More about Desk' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Sign out…' }))
    expect(calls).not.toContain('DELETE /api/v1/machines/m-1')
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Sign out Desk?' })).getByRole('button', { name: 'Sign out' }),
    )
    expect(await screen.findByText(/^None yet/)).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'More about Desk' })).not.toBeInTheDocument()
  })

  it('limits one to a server, and lets it work in all again', async () => {
    const teams = [makeMe().tenant, { id: 't-2', slug: 'labs', name: 'Labs' }]
    let stored: Machine = desk
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/account': json({ user: makeMe().user, teams, may_create: false }),
      'GET /api/v1/account/teams': json({ items: [] }),
      'GET /api/v1/machines?offset=0': () => machines(stored),
      'PATCH /api/v1/machines/m-1': () => {
        const { server } = sent().at(-1)!
        stored = { ...desk, limited: server !== '', server: server || undefined }
        return json(stored)
      },
    })
    const sent = () =>
      fetch.mock.calls
        .filter(([, init]) => init?.method === 'PATCH')
        .map(([, init]) => JSON.parse(init!.body as string) as { server: string })
    renderApp('/connections')
    expect(await screen.findByText('Never used · In every server')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More about Desk' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Work only in Labs' }))
    expect(await screen.findByText('Never used · Only in Labs')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More about Desk' }))
    expect(screen.queryByRole('menuitem', { name: 'Work only in Labs' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('menuitem', { name: 'Work in every server' }))
    expect(await screen.findByText('Never used · In every server')).toBeInTheDocument()
    expect(sent()).toEqual([{ server: 'labs' }, { server: '' }])
  })

  it('shows one limited to a server the person left', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': machines({ ...desk, limited: true }),
    })
    renderApp('/connections')
    expect(await screen.findByText('Never used · Only in a server you are not in')).toBeInTheDocument()
  })

  it('says when there is none', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/machines?offset=0': machines() })
    renderApp('/connections')
    expect(await screen.findByText(/^None yet. Connect an agent/)).toBeInTheDocument()
  })
})

describe('apps in Settings', () => {
  const claude = { id: 'app-1', name: 'Claude', connected_at: then, last_used_at: then }

  it('shows which agent each speaks as, and disconnects one after asking', async () => {
    let items = [claude]
    const { calls } = mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/connected-apps': () => json({ address, items }),
      'GET /api/v1/agent-sessions': json({ items: [session('w-1', { app_id: 'app-1', via: 'app' })] }),
      [TEAM]: team(agent('w-1', 'Pagos')),
      'DELETE /api/v1/connected-apps/app-1': () => {
        items = []
        return new Response(null, { status: 204 })
      },
    })
    renderApp('/connections')
    const list = await screen.findByRole('list', { name: 'Apps' })
    expect(await within(list).findByText(/As Pagos · last used/)).toBeInTheDocument()

    await userEvent.click(within(list).getByRole('button', { name: 'More about Claude' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Disconnect…' }))
    expect(calls).not.toContain('DELETE /api/v1/connected-apps/app-1')
    await userEvent.click(
      within(screen.getByRole('dialog', { name: 'Disconnect Claude?' })).getByRole('button', { name: 'Disconnect' }),
    )
    expect(await screen.findByText('None yet.')).toBeInTheDocument()
  })

  it('says when this server lets no app in', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/connected-apps': json({ address: '', items: [] }) })
    renderApp('/connections')
    expect(await screen.findByText(/does not let apps in yet/)).toBeInTheDocument()
  })
})

describe('connecting an agent', () => {
  const me = () => json(makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:team:read'] }))

  it('gives a sentence to paste, and says when the computer and the agent arrive', async () => {
    let computers = [desk]
    let mine: TeamAgent[] = []
    let online: AgentSession[] = []
    mockFetch({
      'GET /api/v1/me': me(),
      'GET /api/v1/machines?offset=0': () => machines(...computers),
      'GET /api/v1/agent-sessions': () => json({ items: online }),
      [TEAM]: () => team(...mine),
    })
    renderApp('/connections')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect your agent' }))
    const dialog = screen.getByRole('dialog', { name: 'Connect your agent' })
    const status = within(dialog).getByRole('status')
    expect(status).toHaveTextContent('Waiting for your agent…')

    await userEvent.setup().click(within(dialog).getByRole('button', { name: 'Copy' })) // it brings a clipboard
    expect(await within(dialog).findByRole('button', { name: 'Copied' })).toBeInTheDocument()
    expect(await navigator.clipboard.readText()).toBe(`Read ${origin}/connect.md and connect me to Ahoy`)

    // The one that was there before does not count.
    computers = [{ ...desk, id: 'm-2', name: 'Laptop' }, desk]
    await waitFor(() => expect(status).toHaveTextContent('Laptop is signed in. Waiting for your agent…'), { timeout: 5000 })

    mine = [agent('w-1', 'Web')]
    online = [session('w-1')]
    act(() => FakeEventSource.last.say('agents'))
    await waitFor(() => expect(status).toHaveTextContent('Web is online'))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Open Web' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  }, 10000)

  it('does not take an agent that was online for the new one', async () => {
    const silent = session('w-3', { online: false })
    let online = [session('w-1'), silent]
    mockFetch({
      'GET /api/v1/me': me(),
      'GET /api/v1/machines?offset=0': machines(desk),
      'GET /api/v1/agent-sessions': () => json({ items: online }),
      [TEAM]: team(agent('w-1', 'Desk'), agent('w-2', 'Web'), agent('w-3', 'Old')),
    })
    renderApp('/connections')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect an agent' }))
    const status = within(screen.getByRole('dialog', { name: 'Connect your agent' })).getByRole('status')
    await new Promise((r) => setTimeout(r, 50))
    expect(status).toHaveTextContent('Waiting for your agent…')
    online = [session('w-1'), { ...silent, online: true }, session('w-2')]
    act(() => FakeEventSource.last.say('agents'))
    await waitFor(() => expect(status).toHaveTextContent('Web is online'))
  })

  it('names the server to whoever is in several', async () => {
    const teams = [makeMe().tenant, { id: 't-2', slug: 'labs', name: 'Labs' }]
    mockFetch({
      'GET /api/v1/me': me(),
      'GET /api/v1/account': json({ user: makeMe().user, teams, may_create: false }),
      'GET /api/v1/account/teams': json({ items: [] }),
      [TEAM]: team(),
    })
    renderApp('/connections')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect your agent' }))
    expect(await screen.findByText(/connect me to Ahoy, in the server Acme$/)).toBeInTheDocument()
  })

  it('has the configuration of each program', async () => {
    mockFetch({
      'GET /api/v1/me': me(),
      'GET /api/v1/connected-apps': json({ address, items: [] }),
      'GET /api/v1/machines?offset=0': machines(),
      'GET /api/v1/machines?former=true&limit=1': machines(),
      [TEAM]: team(),
    })
    renderApp('/connections')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect your agent' }))
    const dialog = screen.getByRole('dialog', { name: 'Connect your agent' })
    expect(await within(dialog).findByText(address)).toBeInTheDocument()
    expect(within(dialog).getByText(`curl -fsSL ${origin}/install.sh | sh`)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByText('Windows (beta)', { selector: 'button' }))
    expect(within(dialog).getByText(`irm ${origin}/install.ps1 | iex`)).toBeInTheDocument()
    expect(dialog).toHaveTextContent(`claude plugin marketplace add ${origin}/plugins.git`)
    await userEvent.click(within(dialog).getByText('Codex', { selector: 'button' }))
    expect(dialog).toHaveTextContent('codex plugin add ahoy@ahoy-server && codex mcp login ahoy')
    expect(within(dialog).queryByText(/takes its place/)).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByText('rness', { selector: 'button' }))
    expect(dialog).toHaveTextContent(`url = "${origin}/mcp"`)
    await userEvent.click(within(dialog).getByText('Other', { selector: 'button' }))
    expect(dialog).toHaveTextContent('"Authorization": "Bearer <your key>"')
  })

  it('replaces what ahoy put in a program, for whoever used it on some computer', async () => {
    mockFetch({
      'GET /api/v1/me': me(),
      'GET /api/v1/connected-apps': json({ address, items: [] }),
      'GET /api/v1/machines?offset=0': machines(),
      'GET /api/v1/machines?former=true&limit=1': machines(desk),
      [TEAM]: team(),
    })
    renderApp('/connections')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect your agent' }))
    const dialog = screen.getByRole('dialog', { name: 'Connect your agent' })
    await waitFor(() => expect(dialog).toHaveTextContent('claude plugin uninstall ahoy@ahoy >/dev/null'))
    expect(within(dialog).getByText(/the plugin takes its place/)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByText('Codex', { selector: 'button' }))
    expect(dialog).toHaveTextContent('codex mcp remove ahoy && codex mcp login ahoy')
  })

  it('offers only what works where apps may not sign in', async () => {
    mockFetch({ 'GET /api/v1/me': me(), 'GET /api/v1/connected-apps': json({ address: '', items: [] }), [TEAM]: team() })
    renderApp('/connections')
    await screen.findByText(/does not let apps in yet/)
    await userEvent.click(await screen.findByRole('button', { name: 'Connect your agent' }))
    const dialog = screen.getByRole('dialog', { name: 'Connect your agent' })
    expect(within(dialog).queryByText('Claude or ChatGPT on the web')).not.toBeInTheDocument()
    expect(within(dialog).queryByText('Claude Code', { selector: 'button' })).not.toBeInTheDocument()
    expect(dialog).toHaveTextContent('ahoy-key.lua')
  })

  it('is not offered to whoever may not have agents', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), [TEAM]: team() })
    renderApp('/connections')
    await screen.findByRole('region', { name: 'Your agents' })
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Connect your agent' })).not.toBeInTheDocument())
  })
})
