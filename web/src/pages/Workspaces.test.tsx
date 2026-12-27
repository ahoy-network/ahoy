import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Workspace } from '@/lib/api'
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
    expect(post?.[1]?.body).toBe('{"handle":"laptop","name":"Laptop","description":""}')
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
    expect(patch?.[1]?.body).toBe('{"name":"Laptop 2","description":"Runs on my machine","wake_policy":"approval"}')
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

  it('is read-only without the write permission', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/workspaces?offset=0': page(laptop) })
    renderApp('/workspaces')
    expect(await screen.findByText('Laptop')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New workspace' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Pause Laptop' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit Laptop' })).not.toBeInTheDocument()
  })
})
