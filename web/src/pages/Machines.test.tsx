import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Machine } from '@/lib/api'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const desk: Machine = {
  id: 'm-1',
  name: 'Desk',
  hint: 'ab12',
  created_at: '2026-01-02T12:00:00Z',
  last_used_at: null,
  revoked_at: null,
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

  it('says when there is none', async () => {
    mockFetch({ 'GET /api/v1/me': json(makeMe()), 'GET /api/v1/machines?offset=0': page() })
    renderApp('/me')
    expect(await screen.findByText('You are not signed in on any machine.')).toBeInTheDocument()
  })
})
