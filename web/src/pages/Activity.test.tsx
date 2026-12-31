import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { brief } from '@/lib/activity'
import type { Activity, ConnectorCall, Message, Room } from '@/lib/api'
import { makeMessage } from '@/test/room'
import { json, makeMe, renderApp } from '@/test/utils'

const launch = { id: 'r-1', slug: 'launch', name: 'Launch', kind: 'room', actions: ['post'] } as unknown as Room
const list = (...items: unknown[]) => json({ items, page: { limit: 200, offset: 0, total: items.length } })
const bob = makeMessage(2).author
const ann: Message['author'] = { kind: 'person', user_id: 'u-1', handle: 'ann', name: 'Ann' }

const mention = (seq: number, body: string, unread: boolean): Activity => ({
  kind: 'mention',
  unread,
  message: makeMessage(seq, { body, author: bob, mentions: [{ user_id: 'u-1', handle: 'ann' }] }),
})
const thread = (seq: number, body: string, unread: number): Activity => ({
  kind: 'thread',
  unread: unread > 0,
  message: makeMessage(seq, {
    body,
    replies: 2,
    thread: { authors: [bob, ann], last: { id: `x-${seq}`, seq: 9, text: `answer to ${body}`, created_at: '2026-01-02T12:00:00Z' }, unread },
  }),
})
const call = (id: string, tool: string): ConnectorCall => ({
  id, connector: 'Bookings', tool, arguments: {}, room_id: 'r-1', state: 'asked',
  agent: { workspace_id: 'w-1', handle: 'ann/laptop', name: 'Laptop' }, created_at: '2026-01-02T12:00:00Z',
})

function serve(items: Activity[], calls: ConnectorCall[] = []) {
  let all = items
  const asked: string[] = []
  const routes: Record<string, (query: string) => Response> = {
    'GET /api/v1/me': () => json(makeMe({ permissions: ['ahoy:room:read', 'ahoy:team:read'] })),
    'GET /api/v1/rooms': () => list(launch),
    'GET /api/v1/rooms/r-1/members': () => list(),
    'GET /api/v1/dms': () => list(),
    'GET /api/v1/people': () => list(),
    'GET /api/v1/team/agents': () => list(),
    'GET /api/v1/drafts': () => list(),
    'GET /api/v1/connector-calls': () => json({ items: calls }),
    'GET /api/v1/context/proposals': () => list(),
    'GET /api/v1/unread': () =>
      json({
        items: [
          {
            room_id: 'r-1',
            messages: 3,
            mentions: all.filter((a) => a.kind === 'mention' && a.unread).length,
            threads: all.reduce((n, a) => n + (a.message.thread?.unread ?? 0), 0),
          },
        ],
      }),
    'GET /api/v1/activity': (query) => {
      const kind = new URLSearchParams(query).get('kind')
      return json({ items: all.filter((a) => !kind || a.kind === kind), page: { more: false } })
    },
    'PUT /api/v1/activity/read': () => {
      all = all.map((a) => ({ ...a, unread: false, message: { ...a.message, thread: a.message.thread && { ...a.message.thread, unread: 0 } } }))
      return new Response(null, { status: 204 })
    },
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((path: string, init?: RequestInit) => {
      const [at, query = ''] = path.split('?')
      asked.push(`${init?.method ?? 'GET'} ${path}`)
      return Promise.resolve(routes[`${init?.method ?? 'GET'} ${at}`]?.(query) ?? json({}, 404))
    }),
  )
  return asked
}

const rows = async () => within(await screen.findByRole('list', { name: 'Said to you' })).findAllByRole('listitem')

describe('the activity of someone', () => {
  it('has who called them and what was said in their threads, and reads all at once', async () => {
    serve([mention(3, 'can you look, @ann?', true), thread(1, 'who comes?', 2), thread(2, 'done', 0)])
    renderApp('/activity')
    const [first, second, third] = await rows()
    await waitFor(() => expect(first).toHaveTextContent('Mention in #launch'))
    expect(first).toHaveTextContent(/Bob.*can you look, @ann\?/)
    expect(within(first!).getByRole('link')).toHaveAttribute('href', '/rooms/r-1?at=msg-3')
    expect(within(first!).getByRole('img', { name: 'Unread' })).toBeInTheDocument()
    await waitFor(() => expect(second).toHaveTextContent('Bob and you'))
    expect(second).toHaveTextContent('answer to who comes?')
    expect(second).toHaveTextContent('Thread in #launch')
    expect(within(second!).getByRole('link')).toHaveAttribute('href', '/rooms/r-1?thread=msg-1')
    expect(within(third!).queryByRole('img', { name: 'Unread' })).not.toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'Activity 3' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Needs you' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Mark all as read' }))
    await waitFor(() => expect(screen.queryByRole('img', { name: 'Unread' })).not.toBeInTheDocument())
    expect(await screen.findByRole('link', { name: 'Activity' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mark all as read' })).not.toBeInTheDocument()
  })

  it('shows only one kind, and keeps it in the address', async () => {
    const asked = serve([mention(3, 'look, @ann', false), thread(1, 'who comes?', 0)])
    renderApp('/activity')
    expect(await rows()).toHaveLength(2)
    await userEvent.click(screen.getByRole('button', { name: 'Mentions' }))
    await waitFor(async () => expect(await rows()).toHaveLength(1))
    expect(asked).toContain('GET /api/v1/activity?offset=0&kind=mention')
    await userEvent.click(screen.getByRole('button', { name: 'Threads' }))
    await waitFor(async () => expect((await rows())[0]).toHaveTextContent('answer to who comes?'))
    expect(screen.getByRole('button', { name: 'Threads' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('has first what waits for a decision, a few of them', async () => {
    serve([mention(3, 'look, @ann', true)], [call('c-1', 'book'), call('c-2', 'cancel'), call('c-3', 'move'), call('c-4', 'pay')])
    renderApp('/activity')
    const waiting = await screen.findByRole('region', { name: 'Needs you' })
    expect(await within(waiting).findAllByRole('article')).toHaveLength(3)
    expect(await screen.findByRole('link', { name: 'Activity 5' })).toBeInTheDocument()
    expect(await rows()).toHaveLength(1)
    await userEvent.click(within(waiting).getByRole('link', { name: '1 more' }))
    expect(await screen.findAllByRole('article')).toHaveLength(4)
    expect(screen.queryByRole('list', { name: 'Said to you' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Needs you 4' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('opens from the addresses it had before', async () => {
    serve([])
    renderApp('/threads')
    expect(await screen.findByText('No threads yet')).toBeInTheDocument()
  })

  it('says when there is nothing', async () => {
    serve([])
    renderApp('/waiting')
    expect(await screen.findByText('Nothing yet')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Needs you' }))
    expect(await screen.findByText('All caught up')).toBeInTheDocument()
  })
})

it('says in a few letters how long ago something was', () => {
  const now = new Date(2026, 5, 10, 15, 0).getTime()
  const at = (...when: [number, number, number, number]) => brief(new Date(2026, ...when).toISOString(), now)
  expect(at(5, 10, 15, 0)).toBe('now')
  expect(at(5, 10, 14, 55)).toBe('5m')
  expect(at(5, 10, 9, 0)).toBe('6h')
  expect(at(5, 9, 20, 0)).toBe('Yesterday')
  expect(at(5, 1, 9, 0)).toBe('Jun 1')
  expect(brief(new Date(2025, 11, 3).toISOString(), now)).toBe('Dec 3, 2025')
  // Before midnight, but not long ago.
  expect(brief(new Date(2026, 5, 9, 23, 0).toISOString(), new Date(2026, 5, 10, 1, 0).getTime())).toBe('2h')
})
