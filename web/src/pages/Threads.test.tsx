import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Message, Paginated, Room } from '@/lib/api'
import { makeMessage } from '@/test/room'
import { json, makeMe, renderApp } from '@/test/utils'

const launch = { id: 'r-1', slug: 'launch', name: 'Launch', kind: 'room', actions: ['post'] } as unknown as Room
const list = (...items: unknown[]) => json({ items, page: { limit: 200, offset: 0, total: items.length } } satisfies Paginated<unknown>)
const bob = makeMessage(2).author
const root = (seq: number, body: string, unread: number): Message =>
  makeMessage(seq, {
    body,
    replies: 1,
    thread: { authors: [bob], last: { id: `x-${seq}`, seq: 9, text: `answer to ${body}`, created_at: '2026-01-02T12:00:00Z' }, unread },
  })

function serve(...items: Message[]) {
  let all = items
  const routes: Record<string, () => Response> = {
    'GET /api/v1/me': () => json(makeMe({ permissions: ['ahoy:room:read', 'ahoy:team:read'] })),
    'GET /api/v1/rooms': () => list(launch),
    'GET /api/v1/rooms/r-1/members': () => list(),
    'GET /api/v1/dms': () => list(),
    'GET /api/v1/people': () => list(),
    'GET /api/v1/team/agents': () => list(),
    'GET /api/v1/unread': () => json({ items: [{ room_id: 'r-1', messages: 0, mentions: 0, threads: all.reduce((n, m) => n + m.thread!.unread, 0) }] }),
    'GET /api/v1/threads': () => json({ items: all, page: { more: false } }),
    'PUT /api/v1/threads/read': () => {
      all = all.map((m) => ({ ...m, thread: { ...m.thread!, unread: 0 } }))
      return new Response(null, { status: 204 })
    },
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((path: string, init?: RequestInit) => Promise.resolve(routes[`${init?.method ?? 'GET'} ${path.split('?')[0]}`]?.() ?? json({}, 404))),
  )
}

describe('the threads of someone', () => {
  it('lists them, and reads them all at once', async () => {
    serve(root(1, 'who comes?', 2), root(2, 'done', 0))
    renderApp('/threads')
    const threads = await screen.findByRole('list', { name: 'Threads' })
    const [first, second] = await within(threads).findAllByRole('listitem')
    await waitFor(() => expect(first).toHaveTextContent('#launch'))
    expect(within(first!).getByRole('link')).toHaveAttribute('href', '/rooms/r-1?thread=msg-1')
    expect(first).toHaveTextContent('2 new')
    expect(first).toHaveTextContent('Bob: answer to who comes?')
    expect(second).not.toHaveTextContent('new')
    // The channel has nothing new outside of its threads.
    expect(await screen.findByRole('link', { name: 'Threads 2' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'launch' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Mark all as read' }))
    await waitFor(() => expect(first).not.toHaveTextContent('new'))
    expect(await screen.findByRole('link', { name: 'Threads' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mark all as read' })).not.toBeInTheDocument()
  })

  it('says when there are none', async () => {
    serve()
    renderApp('/threads')
    expect(await screen.findByText('No threads yet')).toBeInTheDocument()
  })
})
