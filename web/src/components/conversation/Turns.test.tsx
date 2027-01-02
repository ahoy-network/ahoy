import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'

import type { BotAsk, BotTurn } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { FakeRoom } from '@/test/room'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const launch = {
  id: 'r-1',
  kind: 'room',
  slug: 'launch',
  name: 'Launch',
  topic: '',
  visibility: 'team',
  join_policy: 'open',
  wake_mode: 'mentions',
  context_requires_approval: false,
  agents_paused: false,
  role: 'owner',
  actions: ['post', 'manage'],
  people: 1,
  agents: 1,
  created_at: '2026-01-01T00:00:00Z',
}

const free: BotTurn = { place: 1, state: 'bot', ends_in: 0, minutes: 10, ended: '', revision: 0 }
const stopping: BotTurn = { ...free, state: 'stopping', ends_in: 30 }
const taken: BotTurn = { ...free, state: 'taken', ends_in: 600 }
const ask: BotAsk = {
  id: 'a-1',
  bot: { workspace_id: 'w-1', handle: 'browser', name: 'Browser' },
  place: 2,
  room_id: 'r-1',
  message_id: 'm-9',
  text: 'Sign in to the bank',
  created_at: '2026-01-01T00:00:00Z',
  ends_at: '2026-01-02T00:00:00Z',
}

function open(path: string, { turns = [free], asks = [] as BotAsk[], places = 1 } = {}) {
  vi.stubGlobal('EventSource', FakeEventSource)
  const me = makeMe({ permissions: ['ahoy:room:read', 'ahoy:message:send', 'ahoy:team:read', 'ahoy:workspace:read', 'ahoy:workspace:write'] })
  const now = { turns, asks }
  const sent: unknown[] = []
  const bot = {
    id: 'm-2', kind: 'agent', user_id: me.user.id, workspace_id: 'w-1', handle: 'browser', name: 'Browser', role: 'member', effective_role: 'member', joined_at: '2026-01-01T00:00:00Z',
  }
  const addresses = Array.from({ length: places }, (_, i) => `https://screen-${i + 1}.bots.test`)
  const opens = (n: number) => ({
    [`POST /api/v1/workspaces/w-1/pages/screen/${n}/open`]: json({ address: `https://screen-${n}.bots.test/enter`, pass: 'p' }),
    [`GET https://screen-${n}.bots.test/.ahoy/panel.js`]: () => new Response(''),
  })
  const mock = mockFetch({
    'GET /api/v1/me': json(me),
    'GET /api/v1/rooms/r-1': json(launch),
    'GET /api/v1/rooms/r-1/members?limit=200&offset=0': json({ items: [bot], page: { limit: 200, offset: 0, total: 1 } }),
    'GET /api/v1/rooms/r-1/panels': json({ items: [] }),
    'GET /api/v1/workspaces/w-1/setup': json({
      name: 'Browser', about: '', settings: [], missing: [], turns: { minutes: 10, bot_can_ask: true },
      pages: [{ id: 'screen', name: 'Screen', access: 'owner', beside: 'turns', on: true, addresses }],
    }),
    'GET /api/v1/workspaces/w-1/run': json({ on: true, serving: true, state: 'running', missing: [], environments: places, up: places }),
    'GET /api/v1/workspaces/w-1/turns': () => json({ items: now.turns }),
    'GET /api/v1/bot-asks': () => json({ items: now.asks }),
    ...opens(1),
    ...opens(2),
  })
  const talk = new FakeRoom()
  talk.say('Pay the bill', { id: 'm-9' })
  const rest = globalThis.fetch
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    const [method, at] = [init?.method ?? 'GET', String(input)]
    const body = init?.body ? (JSON.parse(String(init.body)) as { do?: string }) : undefined
    if (method === 'POST' && /\/turns\/|\/bot-asks\//.test(at)) {
      sent.push([at.replace('/api/v1/', ''), body])
      if (at.includes('/bot-asks/')) {
        now.asks = []
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      const place = Number(at.split('/').pop())
      const turn = { ...(body?.do === 'take' ? stopping : body?.do === 'extend' ? taken : { ...free, ended: 'given' as const }), place }
      now.turns = now.turns.map((t) => (t.place === place ? turn : t))
      return Promise.resolve(json(turn))
    }
    const answer = talk.answer(method, at, body)
    return answer ? Promise.resolve(answer) : rest(input, init)
  })
  renderApp(path)
  return { ...mock, now, sent }
}

const page = '/rooms/r-1?details=bot/w-1/screen'
const bar = () => screen.findByRole('group', { name: 'Control of Browser' })

describe('the control of what a bot shares', () => {
  beforeEach(() => void vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(() => {}))
  afterEach(() => vi.restoreAllMocks())

  it('is only to look at until the bot stopped', async () => {
    const { now, sent } = open(page)
    const frame = await screen.findByTitle('Screen')
    expect(screen.getByTestId('cover')).toBeInTheDocument()
    expect(frame).toHaveAttribute('inert')
    expect(screen.queryByRole('button', { name: /in another tab/ })).toBeNull()
    fireEvent.click(within(await bar()).getByRole('button', { name: 'Take control' }))
    expect(await screen.findByText('Stopping Browser…')).toBeInTheDocument()
    expect(screen.getByTestId('cover')).toBeInTheDocument()
    now.turns = [taken]
    await act(() => FakeEventSource.last.say('agents'))
    expect(await screen.findByText(/You have the control of Browser/)).toHaveTextContent(/10:00|9:5\d/)
    expect(screen.queryByTestId('cover')).toBeNull()
    expect(screen.getByTitle('Screen')).toBe(frame) // it was not loaded again
    expect(frame).not.toHaveAttribute('inert')
    expect(sent).toEqual([['workspaces/w-1/turns/1', { do: 'take' }]])
  })

  it('tells the page whose turn it is, and nobody else', async () => {
    const { now } = open(page)
    const frame = await screen.findByTitle<HTMLIFrameElement>('Screen')
    const told = vi.spyOn(frame.contentWindow!, 'postMessage').mockImplementation(() => {})
    const ready = (source: Window | null) => window.dispatchEvent(new MessageEvent('message', { source, data: { type: 'ahoy:ready' } }))
    act(() => void ready(window))
    expect(told).not.toHaveBeenCalled()
    act(() => void ready(frame.contentWindow))
    expect(told).toHaveBeenLastCalledWith({ type: 'ahoy:turn', mine: false }, 'https://screen-1.bots.test')
    now.turns = [taken]
    await act(() => FakeEventSource.last.say('agents'))
    await screen.findByText(/You have the control/)
    act(() => void ready(frame.contentWindow))
    expect(told).toHaveBeenLastCalledWith({ type: 'ahoy:turn', mine: true }, 'https://screen-1.bots.test')
  })

  it('fills a phone while one has it, with a bar to leave and to give it back', async () => {
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: true, media, addEventListener: () => {}, removeEventListener: () => {} }))
    const { now, sent } = open(page)
    const frame = await screen.findByTitle('Screen')
    expect(frame.closest('[data-full]')).toBeNull()
    now.turns = [taken]
    await act(() => FakeEventSource.last.say('agents'))
    await waitFor(() => expect(frame.closest('[data-full]')).not.toBeNull())
    expect(screen.getByTitle('Screen')).toBe(frame) // it was not loaded again
    const slim = within(await bar())
    expect(slim.getByRole('link', { name: 'Close details' })).toBeInTheDocument()
    expect(slim.getByRole('button', { name: 'Add a note' })).toBeInTheDocument()
    fireEvent.click(slim.getByRole('button', { name: 'Give back' }))
    await waitFor(() => expect(frame.closest('[data-full]')).toBeNull())
    expect(sent).toEqual([['workspaces/w-1/turns/1', { do: 'give' }]])
  })

  it('is given back with a note', async () => {
    const { sent } = open(page, { turns: [taken] })
    fireEvent.click(await screen.findByRole('button', { name: 'Add a note' }))
    fireEvent.change(screen.getByLabelText('Note for Browser'), { target: { value: ' I signed in ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Give back' }))
    expect(await screen.findByText(/Browser has the control/)).toBeInTheDocument()
    expect(sent).toEqual([['workspaces/w-1/turns/1', { do: 'give', note: 'I signed in' }]])
  })

  it('offers more time in the last minute', async () => {
    const { sent } = open(page, { turns: [{ ...taken, ends_in: 50 }] })
    expect(await screen.findByText('Browser takes it back when the time ends')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'More time' }))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'More time' })).toBeNull())
    expect(sent).toEqual([['workspaces/w-1/turns/1', { do: 'extend' }]])
  })

  it('says that the time ended', async () => {
    const { now } = open(page, { turns: [taken] })
    await screen.findByText(/You have the control/)
    now.turns = [{ ...free, ended: 'time' }]
    await act(() => FakeEventSource.last.say('agents'))
    expect(await screen.findByText(/Your time ended/)).toBeInTheDocument()
    expect(screen.getByTestId('cover')).toBeInTheDocument()
  })

  it('goes on with the page closed, and the conversation says so', async () => {
    open('/rooms/r-1', { turns: [free, { ...taken, place: 2 }], places: 2 })
    const held = await bar()
    expect(held).toHaveTextContent('You have the control of Browser')
    fireEvent.click(within(held).getByRole('link', { name: 'Open' }))
    await screen.findByTitle('Screen')
    expect(screen.getByLabelText('Environment')).toHaveTextContent('Environment 2')
    expect(screen.getAllByRole('group', { name: 'Control of Browser' })).toHaveLength(1)
  })

  it('opens from what the bot asks for, under its message', async () => {
    const { sent } = open('/rooms/r-1', { asks: [ask], turns: [free, { ...free, place: 2 }], places: 2 })
    expect(await screen.findByText('Sign in to the bank')).toBeInTheDocument()
    fireEvent.click(await screen.findByRole('link', { name: 'Open Screen' }))
    await screen.findByTitle('Screen')
    expect(screen.getByLabelText('Environment')).toHaveTextContent('Environment 2')
    fireEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(await screen.findByText(/You told Browser that it is done/)).toBeInTheDocument()
    expect(sent).toEqual([['bot-asks/a-1', { done: true }]])
  })
})
