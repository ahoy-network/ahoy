import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Person } from '@/lib/api'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const reader = makeMe({ permissions: ['ahoy:room:read'] })
const ann: Person = {
  id: 'u-1',
  handle: 'ann',
  name: 'Ann',
  email: 'ann@acme.test',
  last_seen_at: '2026-01-02T12:00:00Z',
}
const bob: Person = { ...ann, id: 'u-2', handle: 'bob', name: '', email: 'bob@acme.test' }
const page = (items: Person[], total = items.length, offset = 0) => json({ items, page: { total, limit: 50, offset } })

describe('people page', () => {
  it('lists the team, marks the caller and loads further pages', async () => {
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people?offset=0': page([ann], 2),
      'GET /api/v1/people?offset=1': page([bob], 2, 1),
    })
    renderApp('/people')
    const list = await screen.findByRole('list', { name: 'People' })
    expect(within(list).getByText('@ann')).toBeInTheDocument()
    expect(within(list).getByText('You')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Load more' }))
    expect(await within(list).findByText('@bob')).toBeInTheDocument()
    expect(within(list).getAllByText('You')).toHaveLength(1)
    expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument()
  })

  it('shows an error and can retry', async () => {
    let up = false
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people?offset=0': () =>
        up ? page([ann]) : json({ error: { code: 'INTERNAL', message: 'db is down' } }, 500),
    })
    renderApp('/people')
    expect(await screen.findByRole('alert')).toHaveTextContent('db is down')
    up = true
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('@ann')).toBeInTheDocument()
  })

  it('is hidden and refused without ahoy:room:read', async () => {
    const { calls } = mockFetch({ 'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:workspace:read'] })) })
    renderApp('/people')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not allowed')
    expect(screen.queryByRole('link', { name: 'People' })).not.toBeInTheDocument()
    expect(calls.filter((c) => c.includes('/people'))).toEqual([])
  })
})

describe('own handle', () => {
  it('sends the new handle and shows the saved one', async () => {
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people/me': json(ann),
      'PATCH /api/v1/people/me': json({ ...ann, handle: 'annie' }),
    })
    renderApp('/me')
    const input = await screen.findByRole('textbox', { name: 'Handle' })
    expect(input).toHaveValue('ann')
    const save = screen.getByRole('button', { name: 'Save' })
    expect(save).toBeDisabled()

    await userEvent.clear(input)
    await userEvent.type(input, 'annie')
    await userEvent.click(save)
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
    const patch = fetch.mock.calls.find(([, init]) => init?.method === 'PATCH')
    expect(patch?.[1]?.body).toBe('{"handle":"annie"}')
    expect(save).toBeDisabled()
  })

  it('explains a refused handle and clears the error on edit', async () => {
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people/me': json(ann),
      'GET /api/v1/machines?offset=0': page([]),
      'PATCH /api/v1/people/me': json({ error: { code: 'CONFLICT', message: 'handle bob is taken' } }, 409),
    })
    renderApp('/me')
    const input = await screen.findByRole('textbox', { name: 'Handle' })
    await userEvent.clear(input)
    await userEvent.type(input, 'bob')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('handle bob is taken')
    await userEvent.type(input, 'by')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('waits for an entry that is still being created', async () => {
    let tries = 0
    mockFetch({
      'GET /api/v1/me': json(reader),
      'GET /api/v1/people/me': () =>
        ++tries < 2 ? json({ error: { code: 'NOT_FOUND', message: 'person not found' } }, 404) : json(ann),
    })
    renderApp('/me')
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Handle' })).toHaveValue('ann'), { timeout: 3000 })
  })
})
