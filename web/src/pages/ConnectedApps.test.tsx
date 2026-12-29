import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const address = 'https://ahoy.test/mcp'
const claude = { id: 'app-1', name: 'Claude', connected_at: '2026-01-02T12:00:00Z', last_used_at: '2026-01-02T12:00:00Z' }

describe('connected apps on the Me page', () => {
  it('shows the address, which agent each app speaks as, and disconnects one after asking', async () => {
    let items = [claude]
    const { calls } = mockFetch({
      'GET /api/v1/me': json(makeMe()),
      'GET /api/v1/connected-apps': () => json({ address, items }),
      'GET /api/v1/agent-sessions': json({
        items: [{ workspace_id: 'w-1', app_id: 'app-1', via: 'app', tool: 'claude-ai', online: true, attached_at: claude.connected_at, last_seen_at: claude.connected_at }],
      }),
      'GET /api/v1/team/agents?limit=200&offset=0': json({
        items: [{ id: 'w-1', owner_id: 'u-1', handle: 'pagos', name: 'Pagos', description: '', paused: false, needs_approval: false, mine: true, session: null }],
        page: { total: 1, limit: 200, offset: 0 },
      }),
      'DELETE /api/v1/connected-apps/app-1': () => {
        items = []
        return new Response(null, { status: 204 })
      },
    })
    renderApp('/me')
    const list = await screen.findByRole('list', { name: 'Connected apps' })
    expect(screen.getByText(address)).toBeInTheDocument()
    expect(await within(list).findByText(/As Pagos · last used/)).toBeInTheDocument()

    await userEvent.click(within(list).getByRole('button', { name: 'Disconnect Claude' }))
    expect(calls).not.toContain('DELETE /api/v1/connected-apps/app-1')
    await userEvent.click(within(within(list).getByRole('group')).getByRole('button', { name: 'Disconnect Claude' }))
    expect(await screen.findByText('You have not connected any app.')).toBeInTheDocument()
  })

  it('says when this server lets no app in', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/connected-apps': json({ address: '', items: [] }) })
    renderApp('/me')
    expect(await screen.findByText(/does not let apps in yet/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Copy' })).not.toBeInTheDocument()
  })
})
