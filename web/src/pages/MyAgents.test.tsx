import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Workspace } from '@/lib/api'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

describe('agents in Settings', () => {
  const agent = (id: string, handle: string): Workspace => ({
    id,
    owner_id: 'u-1',
    handle,
    name: '',
    description: '',
    visibility: 'team',
    wake_policy: 'anyone',
    paused: false,
    show_session: true, bot: false,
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
      'GET /api/v1/workspaces?limit=200&offset=0': () => list(...stored),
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

  it('are apart from the bots they are in charge of', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/workspaces?limit=200&offset=0': list(agent('w-1', 'laptop'), { ...agent('w-2', 'helper'), bot: true }),
    })
    renderApp('/me')
    const names = async (label: string) => within(await screen.findByRole('list', { name: label })).getAllByRole('link').map((a) => a.textContent)
    expect(await names('Agents')).toEqual(['laptop'])
    expect(await names('Bots')).toEqual(['helper'])
  })

  it('are listed without a delete button to whoever may not change them', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/workspaces?limit=200&offset=0': list(agent('w-1', 'old-project')),
    })
    renderApp('/me')
    const agents = await screen.findByRole('list', { name: 'Agents' })
    expect(within(agents).getByText('old-project')).toBeInTheDocument()
    expect(within(agents).queryByRole('button')).not.toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Bots' })).not.toBeInTheDocument()
  })
})
