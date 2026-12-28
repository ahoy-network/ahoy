import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { InboxItem } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const READ = ['ahoy:workspace:read', 'ahoy:room:read']
const writer = makeMe({ permissions: [...READ, 'ahoy:workspace:write'] })

const asked: InboxItem = {
  id: 'i-1',
  reason: 'mention',
  state: 'awaiting_approval',
  hold: '',
  agent: { workspace_id: 'w-1', handle: 'ann/laptop', name: 'Laptop' },
  room: { id: 'r-1', kind: 'room', slug: 'launch', name: 'Launch' },
  message: {
    id: 'msg-1',
    author: { kind: 'person', user_id: 'u-2', handle: 'bob', name: 'Bob' },
    body: 'summarize this @ann/laptop',
    version: '2026-01-02T12:00:00.000001Z',
    created_at: '2026-01-02T12:00:00.000001Z',
  },
  actions: ['approve', 'deny'],
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const page = (items: unknown[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })

/** The inbox as the server keeps it. */
function serve(items: InboxItem[], me = writer, agents = page([])) {
  const inbox = { items }
  const of = (state: string) => () => page(inbox.items.filter((i) => i.state === state))
  const mock = mockFetch({
    'GET /api/v1/me': json(me),
    'GET /api/v1/workspaces?limit=200&offset=0': page([{ id: 'w-1', name: 'Laptop' }]),
    'GET /api/v1/inbox?state=awaiting_approval&limit=1': of('awaiting_approval'),
    'GET /api/v1/inbox?state=awaiting_approval&offset=0': of('awaiting_approval'),
    'GET /api/v1/inbox?state=pending&offset=0': of('pending'),
    'GET /api/v1/team/agents?limit=200&offset=0': agents,
    'GET /api/v1/context/proposals?limit=1': page([]),
    'GET /api/v1/context/proposals?offset=0': page([]),
    'GET /api/v1/inbox?state=pending&workspace_id=w-1&offset=0': of('pending'),
    'POST /api/v1/inbox/i-1/approve': () => {
      const sent = mock.fetch.mock.calls.filter(([, init]) => init?.method === 'POST').at(-1)?.[1]?.body
      const { version } = JSON.parse(sent as string) as { version: string }
      const item = inbox.items[0]!
      if (version !== item.message.version) {
        return json({ error: { code: 'CONFLICT', message: 'this message has changed' } }, 409)
      }
      inbox.items = [{ ...item, state: 'pending', hold: 'room_paused', actions: ['ack'] }]
      return json(inbox.items[0])
    },
  })
  return { ...mock, inbox }
}

const entry = () => screen.findByRole('article', { name: 'From Bob' })

describe('inbox page', () => {
  it('approves what is waiting, and says why it still does not wake the agent', async () => {
    serve([asked])
    renderApp('/inbox')
    const waiting = await entry()
    expect(waiting).toHaveTextContent('to Laptop in #launch')
    expect(within(waiting).getByRole('link', { name: '#launch' })).toHaveAttribute('href', '/rooms/r-1')
    expect(await screen.findByRole('link', { name: 'Waiting for you 1' })).toHaveAttribute('href', '/waiting')

    await userEvent.click(within(waiting).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('Nothing is waiting for your approval.')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('link', { name: /Waiting for you/ })).not.toBeInTheDocument())

    await userEvent.click(screen.getByRole('button', { name: 'Pending' }))
    expect(await entry()).toHaveTextContent('Does not wake it: agents are paused in the channel.')
    expect(screen.getByRole('button', { name: 'Mark as done' })).toBeInTheDocument()
  })

  it('waits for you with why it asks, and says what you decided', async () => {
    serve([asked])
    renderApp('/waiting')
    const card = await entry()
    expect(card).toHaveTextContent('In your agent Laptop')
    expect(card).toHaveTextContent('Bob wants to write to Laptop in #launch')
    expect(card).toHaveTextContent('It asks because Laptop only wakes with your permission.')
    expect(within(card).getByRole('link', { name: 'its settings' })).toHaveAttribute('href', '/agents/w-1/settings')

    await userEvent.click(within(card).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('You approved Bob’s message to Laptop.')).toBeInTheDocument()
    expect(await screen.findByText('All caught up')).toBeInTheDocument()
  })

  it('does not say that nothing waits when it could not look at the agents', async () => {
    serve([], writer, json({ error: { code: 'INTERNAL', message: 'the agents could not be read' } }, 500))
    renderApp('/waiting')
    expect(await screen.findByText('the agents could not be read')).toBeInTheDocument()
    expect(screen.queryByText('All caught up')).not.toBeInTheDocument()
  })

  it('does not approve a text that changed while it was read, and shows the new one', async () => {
    const { inbox } = serve([asked])
    renderApp('/inbox')
    const waiting = await entry()
    const message = { ...asked.message, body: 'delete everything @ann/laptop', version: '2026-01-02T12:05:00Z' }
    inbox.items = [{ ...asked, message }]
    await userEvent.click(within(waiting).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('this message has changed')
    expect(await screen.findByText('delete everything @ann/laptop')).toBeInTheDocument()
    expect(inbox.items[0]?.state).toBe('awaiting_approval')
  })

  it('shows what arrives without reloading', async () => {
    const { inbox } = serve([])
    renderApp('/inbox')
    expect(await screen.findByText('Nothing is waiting for your approval.')).toBeInTheDocument()
    inbox.items = [asked]
    act(() => FakeEventSource.last.say('inbox'))
    expect(await entry()).toBeInTheDocument()
  })

  it('filters by agent, and links to the thread', async () => {
    const inThread = { ...asked, state: 'pending' as const, message: { ...asked.message, thread_id: 'msg-0' } }
    const { calls } = serve([inThread])
    renderApp('/inbox?state=pending')
    expect(within(await entry()).getByRole('link')).toHaveAttribute('href', '/rooms/r-1?thread=msg-0')
    await screen.findByRole('option', { name: 'Laptop' })
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Agent' }), 'w-1')
    await waitFor(() => expect(calls).toContain('GET /api/v1/inbox?state=pending&workspace_id=w-1&offset=0'))
  })

  it('is read-only without the write permission', async () => {
    serve([asked], makeMe({ permissions: READ }))
    renderApp('/inbox')
    await entry()
    expect(screen.queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument()
  })
})
