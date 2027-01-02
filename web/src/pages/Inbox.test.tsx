import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { ConnectorCall, Draft, InboxItem, ToolCall } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { json, makeMe, mockFetch, renderApp, writeIn } from '@/test/utils'

const READ = ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read']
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
function serve(items: InboxItem[], me = writer, agents = page([]), drafts: () => Draft[] = () => []) {
  const inbox = { items, calls: [] as ConnectorCall[], tools: [] as ToolCall[] }
  const of = (state: string) => () => page(inbox.items.filter((i) => i.state === state))
  const mock = mockFetch({
    'GET /api/v1/me': json(me),
    'GET /api/v1/workspaces?limit=200&offset=0': page([{ id: 'w-1', name: 'Laptop' }]),
    'GET /api/v1/inbox?state=awaiting_approval&limit=1': of('awaiting_approval'),
    'GET /api/v1/workspaces/w-1': json({ id: 'w-1', handle: 'laptop', name: 'Laptop', owner_id: 'u-1' }),
    'GET /api/v1/inbox?state=awaiting_approval&offset=0': of('awaiting_approval'),
    'GET /api/v1/inbox?state=awaiting_approval&workspace_id=w-1&offset=0': of('awaiting_approval'),
    'GET /api/v1/team/agents?limit=200&offset=0': agents,
    'GET /api/v1/drafts?limit=200&offset=0': () => page(drafts()),
    'GET /api/v1/connector-calls': () => json({ items: inbox.calls }),
    'GET /api/v1/tool-calls': () => json({ items: inbox.tools }),
    'GET /api/v1/bot-asks': json({ items: [] }),
    'POST /api/v1/tool-calls/t-1': () => {
      inbox.tools = []
      return new Response(null, { status: 204 })
    },
    'POST /api/v1/connector-calls/c-1': () => {
      const [call] = inbox.calls
      inbox.calls = []
      return json({ ...call, state: 'done', result: 'Cancelled.' })
    },
    'POST /api/v1/drafts/d-1/send': () => json({ room_id: 'r-1', message_id: 'msg-9' }),
    'POST /api/v1/drafts/d-1/decline': () => new Response(null, { status: 204 }),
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

describe('what agents were sent, and what waits for the caller', () => {
  it('approves what is waiting, and says why the agent still did not read it', async () => {
    serve([asked])
    renderApp('/agents/w-1/inbox')
    const waiting = await entry()
    expect(waiting).toHaveTextContent('to Laptop in #launch')
    expect(within(waiting).getByRole('link', { name: '#launch' })).toHaveAttribute('href', '/rooms/r-1')
    expect(await screen.findByRole('link', { name: 'Activity 1' })).toHaveAttribute('href', '/activity')

    await userEvent.click(within(waiting).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('Nothing is waiting for your approval.')).toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'Activity' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Pending' }))
    expect(await entry()).toHaveTextContent('It did not read it: agents are paused in the channel.')
    expect(screen.getByRole('button', { name: 'Mark as done' })).toBeInTheDocument()
  })

  it('waits for you with why it asks, and says what you decided', async () => {
    serve([asked])
    renderApp('/activity?show=needs')
    const card = await entry()
    expect(card).toHaveTextContent('Bob wants to write to Laptop in #launch')
    expect(card).toHaveTextContent('It asks because Laptop only answers whoever you approve.')
    expect(within(card).getByRole('link', { name: 'its settings' })).toHaveAttribute('href', '/agents/w-1/settings')

    await userEvent.click(within(card).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('You approved Bob’s message to Laptop.')).toBeInTheDocument()
    expect(await screen.findByText('All caught up')).toBeInTheDocument()
  })

  it('has the answers that agents prepared, to send as they are or changed', async () => {
    const draft: Draft = {
      id: 'd-1',
      origin: 'asked',
      state: 'ready',
      body: 'On time.',
      agent: { workspace_id: 'w-1', handle: 'ann/laptop', name: 'Laptop' },
      room: { id: 'r-1', kind: 'dm', slug: '', name: '' },
      message: { id: 'msg-1', author: asked.message.author, body: 'how is the launch?', created_at: '2026-01-02T12:00:00Z' },
      created_at: '2026-01-02T12:00:00Z',
      updated_at: '2026-01-02T12:00:00Z',
    }
    let open = [draft, { ...draft, id: 'd-2', state: 'asked' as const, body: '' }]
    const { fetch } = serve([], makeMe({ permissions: [...READ, 'ahoy:message:send'] }), page([]), () => open)
    renderApp('/activity?show=needs')
    const card = await screen.findByRole('article', { name: 'Answer to Bob' })
    expect(card).toHaveTextContent('Laptop prepared your answer for Bob')
    expect(card).toHaveTextContent('Bob: how is the launch?')
    expect(card).toHaveTextContent('Sent as you, with Laptop.')
    expect(await screen.findByRole('link', { name: 'Activity 1' })).toBeInTheDocument()

    // One reads it first, and writes in it only to change it.
    expect(card).toHaveTextContent('On time.')
    expect(within(card).queryByRole('textbox')).not.toBeInTheDocument()
    await userEvent.click(within(card).getByRole('button', { name: 'Edit' }))
    const text = within(card).getByRole('textbox', { name: 'Answer' })
    await writeIn(text, '{Backspace}', { over: true })
    expect(within(card).getByRole('button', { name: 'Send' })).toBeDisabled()
    await writeIn(text, 'On Friday.')
    open = []
    await userEvent.click(within(card).getByRole('button', { name: 'Send' }))
    expect(await screen.findByText('You sent the answer to Bob.')).toBeInTheDocument()
    expect(await screen.findByText('All caught up')).toBeInTheDocument()
    const sent = fetch.mock.calls.find(([path]) => path === '/api/v1/drafts/d-1/send')
    expect(JSON.parse(sent?.[1]?.body as string)).toEqual({ body: 'On Friday.' })
  })

  it('asks before an agent uses a connector, and says what came of it', async () => {
    const { inbox, fetch } = serve([])
    inbox.calls = [
      {
        id: 'c-1', connector: 'Bookings', tool: 'cancel_mine', arguments: { hour: '20:00' }, room_id: 'r-1', for: 'Ana', for_id: '519', state: 'asked',
        agent: { workspace_id: 'w-1', handle: 'ann/laptop', name: 'Laptop' }, created_at: '2026-01-02T12:00:00Z',
      },
    ]
    renderApp('/activity?show=needs')
    const card = await screen.findByRole('article', { name: 'Laptop in Bookings' })
    expect(card).toHaveTextContent('Laptop wants to cancel mine in Bookings for Ana (519)')
    expect(card).toHaveTextContent('20:00')
    expect(await screen.findByRole('link', { name: 'Activity 1' })).toBeInTheDocument()
    await userEvent.click(within(card).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('Done: cancel mine in Bookings. Cancelled.')).toBeInTheDocument()
    expect(await screen.findByText('All caught up')).toBeInTheDocument()
    const sent = fetch.mock.calls.find(([path]) => path === '/api/v1/connector-calls/c-1')
    expect(JSON.parse(sent?.[1]?.body as string)).toEqual({ approve: true })
  })

  it('lets an agent do again what is harmless, and offers it for nothing else', async () => {
    const { inbox, fetch } = serve([])
    const call: ConnectorCall = {
      id: 'c-1', connector: 'Bookings', tool: 'book', arguments: {}, room_id: 'r-1', state: 'asked', always: true,
      agent: { workspace_id: 'w-1', handle: 'ann/laptop', name: 'Laptop' }, created_at: '2026-01-02T12:00:00Z',
    }
    inbox.calls = [call, { ...call, id: 'c-2', connector: 'Shop', tool: 'pay', always: undefined }]
    renderApp('/activity?show=needs')
    const card = await screen.findByRole('article', { name: 'Laptop in Bookings' })
    expect(within(screen.getByRole('article', { name: 'Laptop in Shop' })).queryByRole('checkbox')).not.toBeInTheDocument()
    await userEvent.click(within(card).getByRole('checkbox', { name: 'Don’t ask again to book in Bookings' }))
    await userEvent.click(within(card).getByRole('button', { name: 'Approve' }))
    await screen.findByText(/^Done: book in Bookings/)
    const sent = fetch.mock.calls.find(([path]) => path === '/api/v1/connector-calls/c-1')
    expect(JSON.parse(sent?.[1]?.body as string)).toEqual({ approve: true, always: true })
  })

  it('asks before a bot changes something with a tool, and warns of what cannot be undone', async () => {
    const { inbox, fetch } = serve([])
    const call: ToolCall = {
      id: 't-1', tool: 'Linear', action: 'create_issue', kind: 'change', arguments: [{ name: 'id', value: '12345678901234567890' }, { name: 'title', value: 'Broken \u202esign-in' }], room_id: 'r-1', message_id: 'm-1', always: true,
      bot: { workspace_id: 'w-1', handle: 'ann/helper', name: 'Helper' }, created_at: '2026-01-02T12:00:00Z', ends_at: '2026-01-03T12:00:00Z',
    }
    inbox.tools = [call, { ...call, id: 't-2', tool: 'Notion', action: 'deletePage', kind: 'delete', always: false }]
    renderApp('/activity?show=needs')
    const card = await screen.findByRole('article', { name: 'Helper in Linear' })
    expect(card).toHaveTextContent('Helper wants to create issue in Linear')
    expect(card).toHaveTextContent('titleBroken \\u202esign-in')
    expect(card).toHaveTextContent('12345678901234567890')
    expect(card).not.toHaveTextContent('undo')
    const other = screen.getByRole('article', { name: 'Helper in Notion' })
    expect(other).toHaveTextContent('Helper wants to delete page in Notion')
    expect(other).toHaveTextContent('It may not be possible to undo it.')
    expect(within(other).queryByRole('checkbox')).not.toBeInTheDocument()
    await userEvent.click(within(card).getByRole('checkbox', { name: 'Don’t ask again to create issue in Linear' }))
    await userEvent.click(within(card).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('You approved create issue in Linear. Helper does it now, and answers in the conversation.')).toBeInTheDocument()
    const sent = fetch.mock.calls.find(([path]) => path === '/api/v1/tool-calls/t-1')
    expect(JSON.parse(sent?.[1]?.body as string)).toEqual({ approve: true, always: true })
  })

  it('says why not to an agent that wants to use a connector', async () => {
    const { inbox, fetch } = serve([])
    inbox.calls = [
      {
        id: 'c-1', connector: 'Bookings', tool: 'cancel_mine', arguments: {}, room_id: 'r-1', state: 'asked',
        agent: { workspace_id: 'w-1', handle: 'ann/laptop', name: 'Laptop' }, created_at: '2026-01-02T12:00:00Z',
      },
    ]
    renderApp('/activity?show=needs')
    const card = await screen.findByRole('article', { name: 'Laptop in Bookings' })
    expect(card).toHaveTextContent(/Until Sat/)
    await userEvent.click(within(card).getByRole('button', { name: 'Don’t allow' }))
    await userEvent.type(within(card).getByRole('textbox', { name: 'Why not' }), 'ask her first{Enter}')
    await screen.findByText('All caught up')
    const sent = fetch.mock.calls.find(([path]) => path === '/api/v1/connector-calls/c-1')
    expect(JSON.parse(sent?.[1]?.body as string)).toEqual({ approve: false, reason: 'ask her first' })
  })

  it('shows what an agent wants to say to someone, and tells it why it was not sent', async () => {
    let open: Draft[] = [
      {
        id: 'd-1', origin: 'review', state: 'ready', body: 'Shall we meet?', agent: { workspace_id: 'w-1', handle: 'ann/laptop', name: 'Laptop' },
        room: { id: 'r-1', kind: 'dm', slug: '', name: '' }, to: [asked.message.author], created_at: '2026-01-02T12:00:00Z', updated_at: '2026-01-02T12:00:00Z',
      },
    ]
    const { fetch } = serve([], makeMe({ permissions: [...READ, 'ahoy:message:send'] }), page([]), () => open)
    renderApp('/activity?show=needs')
    const card = await screen.findByRole('article', { name: 'Message of Laptop' })
    expect(card).toHaveTextContent('Laptop wrote a message for Bob')
    expect(card).toHaveTextContent('Shall we meet?')
    await userEvent.click(within(card).getByRole('button', { name: 'Don’t send' }))
    await userEvent.type(within(card).getByRole('textbox', { name: 'Why not' }), 'he is away')
    open = []
    await userEvent.click(within(card).getByRole('button', { name: 'Don’t send' }))
    expect(await screen.findByText('You did not send the message for Bob.')).toBeInTheDocument()
    const sent = fetch.mock.calls.find(([path]) => path === '/api/v1/drafts/d-1/decline')
    expect(JSON.parse(sent?.[1]?.body as string)).toEqual({ reason: 'he is away' })
  })

  it('does not say that nothing waits when it could not look at the agents', async () => {
    serve([], writer, json({ error: { code: 'INTERNAL', message: 'the agents could not be read' } }, 500))
    renderApp('/activity?show=needs')
    expect(await screen.findByText('the agents could not be read')).toBeInTheDocument()
    expect(screen.queryByText('All caught up')).not.toBeInTheDocument()
  })

  it('does not approve a text that changed while it was read, and shows the new one', async () => {
    const { inbox } = serve([asked])
    renderApp('/agents/w-1/inbox')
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
    renderApp('/agents/w-1/inbox')
    expect(await screen.findByText('Nothing is waiting for your approval.')).toBeInTheDocument()
    inbox.items = [asked]
    act(() => FakeEventSource.last.say('inbox'))
    expect(await entry()).toBeInTheDocument()
  })

  it('links to the thread', async () => {
    const inThread = { ...asked, state: 'pending' as const, message: { ...asked.message, thread_id: 'msg-0' } }
    serve([inThread])
    renderApp('/agents/w-1/inbox?state=pending')
    expect(within(await entry()).getByRole('link')).toHaveAttribute('href', '/rooms/r-1?thread=msg-0')
  })

  it('has no page for all of the agents: that address goes to what waits for the caller', async () => {
    serve([asked])
    renderApp('/inbox')
    expect(await entry()).toHaveTextContent('Bob wants to write to Laptop in #launch')
    expect(screen.getByRole('button', { name: /^Needs you/ })).toHaveAttribute('aria-pressed', 'true')
  })

  it('is read-only without the write permission', async () => {
    serve([asked], makeMe({ permissions: READ }))
    renderApp('/agents/w-1/inbox')
    await entry()
    expect(screen.queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument()
  })
})
