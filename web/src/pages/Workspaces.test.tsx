import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { IssuedKey, Workspace, WorkspaceKey } from '@/lib/api'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const writer = makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:workspace:write'] })
const laptop: Workspace = {
  id: 'w-1',
  owner_id: 'u-1',
  handle: 'laptop',
  name: 'Laptop',
  description: 'Runs on my machine',
  visibility: 'private',
  wake_policy: 'anyone',
  paused: false,
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const page = (...items: Workspace[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })

describe('workspaces page', () => {
  it('creates one and shows it in the list', async () => {
    let stored: Workspace[] = []
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces?offset=0': () => page(...stored),
      'POST /api/v1/workspaces': () => {
        stored = [laptop]
        return json(laptop, 201)
      },
    })
    renderApp('/workspaces')
    expect(await screen.findByText('You don’t have any workspace yet.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'New workspace' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Laptop')
    expect(screen.getByRole('textbox', { name: 'Handle' })).toHaveValue('laptop')
    await userEvent.click(screen.getByRole('button', { name: 'Create workspace' }))
    const list = await screen.findByRole('list', { name: 'Workspaces' })
    expect(within(list).getByText('Runs on my machine')).toBeInTheDocument()
    expect(screen.queryByRole('form', { name: 'Workspace' })).not.toBeInTheDocument()
    const post = fetch.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[1]?.body).toBe('{"handle":"laptop","name":"Laptop","description":"","visibility":"team"}')
  })

  it('shows a private one to the team', async () => {
    let stored = laptop
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces?offset=0': () => page(stored),
      'PATCH /api/v1/workspaces/w-1': () => {
        stored = { ...laptop, visibility: 'team' }
        return json(stored)
      },
    })
    renderApp('/workspaces')
    expect(await screen.findByText('Can find it: Only me')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Edit Laptop' }))
    const choice = screen.getByRole('combobox', { name: 'Who can find it' })
    expect(within(choice).getAllByRole('option')).toHaveLength(2)
    await userEvent.selectOptions(choice, 'Everyone in the team')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Can find it: Everyone in the team')).toBeInTheDocument()
    const patch = fetch.mock.calls.find(([, init]) => init?.method === 'PATCH')
    expect(JSON.parse(patch?.[1]?.body as string)).toMatchObject({ visibility: 'team' })
  })

  it('edits one without offering to change its handle, and explains a refusal', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces?offset=0': page(laptop),
      'PATCH /api/v1/workspaces/w-1': json({ error: { code: 'VALIDATION', message: 'name is required' } }, 400),
    })
    renderApp('/workspaces')
    await userEvent.click(await screen.findByRole('button', { name: 'Edit Laptop' }))
    expect(screen.queryByRole('textbox', { name: 'Handle' })).not.toBeInTheDocument()
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), ' 2')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Who can wake it' }), 'approval')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('name is required')
    const patch = fetch.mock.calls.find(([, init]) => init?.method === 'PATCH')
    expect(patch?.[1]?.body).toBe(
      '{"name":"Laptop 2","description":"Runs on my machine","visibility":"private","wake_policy":"approval"}',
    )
  })

  it('pauses and resumes one', async () => {
    let stored = laptop
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces?offset=0': () => page(stored),
      'PATCH /api/v1/workspaces/w-1': () => {
        stored = { ...laptop, paused: true }
        return json(stored)
      },
    })
    renderApp('/workspaces')
    await userEvent.click(await screen.findByRole('button', { name: 'Pause Laptop' }))
    expect(await screen.findByRole('button', { name: 'Resume Laptop' })).toBeInTheDocument()
    expect(screen.getByText('Paused')).toBeInTheDocument()
    const patch = fetch.mock.calls.find(([, init]) => init?.method === 'PATCH')
    expect(patch?.[1]?.body).toBe('{"paused":true}')
  })

  it('says which agents are connected, and with what', async () => {
    const named = (id: string, name: string) => ({ ...laptop, id, name, handle: id })
    const session = (workspace_id: string, tool: string, online: boolean) => ({ workspace_id, tool, online, attached_at: laptop.created_at })
    mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces?offset=0': page(named('w-1', 'Backend'), named('w-2', 'Silent'), named('w-3', 'Never')),
      'GET /api/v1/agent-sessions': json({ items: [session('w-1', 'claude-code', true), session('w-2', 'codex', false)] }),
    })
    renderApp('/workspaces')
    const list = await screen.findByRole('list', { name: 'Workspaces' })
    expect(await within(list).findByText('Online · claude-code')).toBeInTheDocument()
    const [backend, silent, never] = within(list).getAllByRole('listitem')
    expect(backend).toHaveTextContent('Online · claude-code')
    expect(silent).toHaveTextContent('Offline')
    expect(never).toHaveTextContent('Offline')
  })

  it('does not call an agent offline when it could not ask', async () => {
    const { calls } = mockFetch({
      'GET /api/v1/me': json(writer),
      'GET /api/v1/workspaces?offset=0': page(laptop),
      'GET /api/v1/agent-sessions': json({ error: { code: 'INTERNAL', message: 'no' } }, 500),
    })
    renderApp('/workspaces')
    expect(await screen.findByText('Laptop')).toBeInTheDocument()
    expect(calls).toContain('GET /api/v1/agent-sessions')
    expect(screen.queryByText('Offline')).not.toBeInTheDocument()
  })

  it('is read-only without the write permission', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/workspaces?offset=0': page(laptop) })
    renderApp('/workspaces')
    expect(await screen.findByText('Laptop')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New workspace' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Pause Laptop' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit Laptop' })).not.toBeInTheDocument()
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

    it('shows the secret once, when the key is made', async () => {
      let stored: WorkspaceKey[] = []
      const issued: IssuedKey = { ...key, secret: 'ahk_the-whole-secret' }
      const { fetch } = mockFetch({
        'GET /api/v1/me': json(writer),
        'GET /api/v1/workspaces?offset=0': page(laptop),
        'GET /api/v1/workspaces/w-1/keys?offset=0': () => keys(...stored),
        'POST /api/v1/workspaces/w-1/keys': () => {
          stored = [key]
          return json(issued, 201)
        },
      })
      renderApp('/workspaces')
      await userEvent.click(await screen.findByRole('button', { name: 'Keys of Laptop' }))
      expect(await screen.findByText('No keys yet.')).toBeInTheDocument()
      await userEvent.type(screen.getByRole('textbox', { name: 'Key name' }), 'Desk')
      await userEvent.click(screen.getByRole('button', { name: 'Create key' }))
      expect(await screen.findByText('ahk_the-whole-secret')).toBeInTheDocument()
      const list = await screen.findByRole('list', { name: 'Keys' })
      expect(within(list).getByText('…ab12')).toBeInTheDocument()
      expect(within(list).queryByText('ahk_the-whole-secret')).not.toBeInTheDocument()
      const post = fetch.mock.calls.find(([, init]) => init?.method === 'POST')
      expect(post?.[1]?.body).toBe('{"name":"Desk"}')

      await userEvent.click(screen.getByRole('button', { name: 'I have copied it' }))
      expect(screen.queryByText('ahk_the-whole-secret')).not.toBeInTheDocument()
    })

    it('revokes a key after asking, and keeps it listed as revoked', async () => {
      let stored = key
      mockFetch({
        'GET /api/v1/me': json(writer),
        'GET /api/v1/workspaces?offset=0': page(laptop),
        'GET /api/v1/workspaces/w-1/keys?offset=0': () => keys(stored),
        'DELETE /api/v1/workspaces/w-1/keys/k-1': () => {
          stored = { ...key, revoked_at: '2026-01-03T12:00:00Z' }
          return json(stored)
        },
      })
      renderApp('/workspaces')
      await userEvent.click(await screen.findByRole('button', { name: 'Keys of Laptop' }))
      expect(await screen.findByText(/never used/)).toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'Revoke Desk' }))
      await userEvent.click(
        within(screen.getByRole('group')).getByRole('button', {
          name: 'Revoke Desk',
        }),
      )
      expect(await screen.findByText('Revoked')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Revoke Desk' })).not.toBeInTheDocument()
    })

    it('lists the keys but does not offer to change them without the write permission', async () => {
      mockFetch({
        'GET /api/v1/me': json(makeMe()),
        'GET /api/v1/workspaces?offset=0': page(laptop),
        'GET /api/v1/workspaces/w-1/keys?offset=0': keys(key),
      })
      renderApp('/workspaces')
      await userEvent.click(await screen.findByRole('button', { name: 'Keys of Laptop' }))
      expect(await screen.findByText('Desk')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Create key' })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Revoke Desk' })).not.toBeInTheDocument()
    })
  })
})
