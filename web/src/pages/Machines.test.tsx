import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Machine, Workspace } from '@/lib/api'
import { choose, json, makeMe, mockFetch, renderApp } from '@/test/utils'

const desk: Machine = {
  id: 'm-1',
  name: 'Desk',
  hint: 'ab12',
  created_at: '2026-01-02T12:00:00Z',
  last_used_at: null,
  revoked_at: null,
  limited: false,
}
const page = (...items: Machine[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })

describe('machines on the Me page', () => {
  it('signs one out after asking, and keeps it listed', async () => {
    let stored = desk
    const { calls } = mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': () => page(stored),
      'DELETE /api/v1/machines/m-1': () => {
        stored = { ...desk, revoked_at: '2026-01-03T12:00:00Z' }
        return json(stored)
      },
    })
    renderApp('/me')
    const list = await screen.findByRole('list', { name: 'Machines' })
    expect(within(list).getByText('…ab12')).toBeInTheDocument()
    expect(within(list).getByText(/never used/)).toBeInTheDocument()

    await userEvent.click(within(list).getByRole('button', { name: 'Sign out Desk' }))
    expect(calls).not.toContain('DELETE /api/v1/machines/m-1')
    await userEvent.click(within(within(list).getByRole('group')).getByRole('button', { name: 'Sign out Desk' }))
    expect(await screen.findByText('Signed out')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Sign out Desk' })).not.toBeInTheDocument()
  })

  it('tells how to connect this computer, and when it is signed in', async () => {
    let stored = [desk]
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/machines?offset=0': () => page(...stored) })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect this computer…' }))
    const dialog = screen.getByRole('dialog', { name: 'Connect this computer' })
    expect(within(dialog).getByRole('textbox', { name: 'Command' })).toHaveValue(
      `curl -fsSL ${window.location.origin}/install.sh | sh`,
    )
    expect(within(dialog).getByRole('status')).toHaveTextContent('Waiting for this computer')

    // The one that was there before does not count.
    await new Promise((r) => setTimeout(r, 50))
    stored = [{ ...desk, id: 'm-2', name: 'Laptop' }, desk]
    await waitFor(() => expect(within(dialog).getByRole('status')).toHaveTextContent('Laptop is signed in'), {
      timeout: 5000,
    })
    expect(await within(screen.getByRole('list', { name: 'Machines' })).findByText('Laptop')).toBeInTheDocument()
  }, 10000)

  it('limits one to a server, and lets it work in all again', async () => {
    const tenant = makeMe().tenant
    const teams = [tenant, { id: 't-2', slug: 'labs', name: 'Labs' }]
    let stored: Machine = desk
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/account': json({ user: makeMe().user, teams, may_create: false }),
      'GET /api/v1/account/teams': json({ items: [] }),
      'GET /api/v1/machines?offset=0': () => page(stored),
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
    renderApp('/me')
    const where = await screen.findByRole('combobox', { name: 'Where Desk works' })
    expect(where).toHaveTextContent('Every server')
    await choose(where, 'Only Labs')
    await waitFor(() => expect(where).toHaveTextContent('Only Labs'))
    await waitFor(() => expect(where).toBeEnabled())
    await choose(where, 'Every server')
    await waitFor(() => expect(sent()).toEqual([{ server: 'labs' }, { server: '' }]))
  })

  it('shows a machine limited to a server the person left', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': page({ ...desk, limited: true }),
    })
    renderApp('/me')
    expect(await screen.findByRole('combobox', { name: 'Where Desk works' })).toHaveTextContent(
      'A server you are not in',
    )
  })

  it('offers the plugins where apps may sign in', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': page(desk),
      'GET /api/v1/machines': page(desk),
      'GET /api/v1/connected-apps': json({ address: 'https://ahoy.test/mcp', items: [] }),
    })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect this computer…' }))
    const dialog = screen.getByRole('dialog', { name: 'Connect this computer' })
    const command = () => (within(dialog).getByRole('textbox', { name: 'Command' }) as HTMLInputElement).value
    expect(command()).toContain('/install.sh')
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Claude Code plugin' }))
    expect(command()).toContain(`claude plugin marketplace add ${window.location.origin}/plugins.git && claude plugin`)
    // There is a computer with ahoy, and it may be this one.
    await waitFor(() =>
      expect(command()).toMatch(/&& { claude plugin uninstall ahoy@ahoy >\/dev\/null 2>&1; claude mcp login \S+; }$/),
    )
    expect(within(dialog).getByText(/the plugin takes its place/)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Codex plugin' }))
    expect(command()).toMatch(/^codex plugin .* && codex mcp remove ahoy && codex mcp login ahoy$/)
    expect(within(dialog).getByText(/hook of Ahoy, trust it/)).toBeInTheDocument()
  })

  it('replaces nothing for whoever never used the program', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': page(),
      'GET /api/v1/connected-apps': json({ address: 'https://ahoy.test/mcp', items: [] }),
    })
    renderApp('/me')
    await userEvent.click(await screen.findByRole('button', { name: 'Connect this computer…' }))
    const dialog = screen.getByRole('dialog', { name: 'Connect this computer' })
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Codex plugin' }))
    expect(within(dialog).getByRole('textbox', { name: 'Command' })).toHaveValue(
      `codex plugin marketplace add ${window.location.origin}/plugins.git && codex plugin add ahoy@ahoy-server && codex mcp login ahoy`,
    )
    expect(within(dialog).queryByText(/takes its place/)).not.toBeInTheDocument()
  })

  it('offers only the program where they may not', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': page(desk),
      'GET /api/v1/machines': page(desk),
      'GET /api/v1/connected-apps': json({ address: '', items: [] }),
    })
    renderApp('/me')
    await screen.findByText(/does not let apps in yet/)
    await userEvent.click(screen.getByRole('button', { name: 'Connect this computer…' }))
    expect(screen.queryByRole('group', { name: 'How to connect' })).not.toBeInTheDocument()
  })

  it('says when there is none', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/machines?offset=0': page() })
    renderApp('/me')
    expect(await screen.findByText('You are not signed in on any machine.')).toBeInTheDocument()
  })
})

describe('agents on the Me page', () => {
  const agent = (id: string, handle: string): Workspace => ({
    id,
    owner_id: 'u-1',
    handle,
    name: '',
    description: '',
    visibility: 'team',
    wake_policy: 'anyone',
    paused: false,
    show_session: true,
    review_answers: false,
    files: 'free',
    created_at: '2026-01-02T12:00:00Z',
    updated_at: '2026-01-02T12:00:00Z',
  })
  const list = (...items: Workspace[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })

  it('deletes several in a row, each after asking', async () => {
    let stored = [agent('w-1', 'old-project'), agent('w-2', 'older-project'), agent('w-3', 'current')]
    const gone = ({ path }: { path: string }) => {
      stored = stored.filter((w) => !path.endsWith(w.id))
      return new Response(null, { status: 204 })
    }
    const { calls } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:workspace:write'] })),
      'GET /api/v1/machines?offset=0': page(),
      'GET /api/v1/workspaces?offset=0': () => list(...stored),
      'DELETE /api/v1/workspaces/w-1': gone,
      'DELETE /api/v1/workspaces/w-2': gone,
    })
    renderApp('/me')
    const agents = await screen.findByRole('list', { name: 'Agents' })
    for (const handle of ['old-project', 'older-project']) {
      await userEvent.click(within(agents).getByRole('button', { name: `Delete ${handle}` }))
      const asking = within(agents).getByRole('group', { name: `Delete ${handle}? This cannot be undone.` })
      await userEvent.click(within(asking).getByRole('button', { name: `Delete ${handle}` }))
      await waitFor(() => expect(within(agents).queryByText(handle)).not.toBeInTheDocument())
    }
    expect(within(agents).getByRole('link', { name: 'current' })).toHaveAttribute('href', '/agents/w-3/settings')
    expect(calls.filter((c) => c.startsWith('DELETE'))).toEqual([
      'DELETE /api/v1/workspaces/w-1',
      'DELETE /api/v1/workspaces/w-2',
    ])
  })

  it('are listed without a delete button to whoever may not change them', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/machines?offset=0': page(),
      'GET /api/v1/workspaces?offset=0': list(agent('w-1', 'old-project')),
    })
    renderApp('/me')
    const agents = await screen.findByRole('list', { name: 'Agents' })
    expect(within(agents).getByText('old-project')).toBeInTheDocument()
    expect(within(agents).queryByRole('button')).not.toBeInTheDocument()
  })
})
