import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import type { BotPage } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { FakeRoom } from '@/test/room'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const address = 'https://orders-1-abc.bots.test/.ahoy/enter'
const orders: BotPage = { id: 'orders', name: 'Orders', access: 'owner', beside: 'shared', on: true, addresses: ['https://orders-1-abc.bots.test'] }
const screenOf: BotPage = { ...orders, id: 'screen', name: 'Screen', beside: '' }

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
const bot = (owner: string) => ({
  id: 'm-2',
  kind: 'agent',
  user_id: owner,
  workspace_id: 'w-1',
  handle: 'clerk',
  name: 'Clerk',
  role: 'member',
  effective_role: 'member',
  joined_at: '2026-01-01T00:00:00Z',
})

const opens = 'POST /api/v1/workspaces/w-1/pages/orders/1/open'

function open(path: string, { mine = true, on = true, pages = [orders, screenOf], reach = () => new Response('') } = {}) {
  vi.stubGlobal('EventSource', FakeEventSource)
  const me = makeMe({ permissions: ['ahoy:room:read', 'ahoy:message:send', 'ahoy:team:read', 'ahoy:workspace:read'] })
  const mock = mockFetch({
    'GET /api/v1/me': json(me),
    'GET /api/v1/rooms/r-1': json(launch),
    'GET /api/v1/rooms/r-1/members?limit=200&offset=0': json({ items: [bot(mine ? me.user.id : 'u-9')], page: { limit: 200, offset: 0, total: 1 } }),
    'GET /api/v1/rooms/r-1/panels': json({ items: [] }),
    'GET /api/v1/workspaces/w-1/setup': json({ name: 'Clerk', about: '', settings: [], missing: [], pages }),
    'GET /api/v1/workspaces/w-1/run': json({ on, serving: on, state: on ? 'running' : '', missing: [], environments: 1, up: 1 }),
    [opens]: json({ address, pass: 'p-1' }),
    'GET https://orders-1-abc.bots.test/.ahoy/panel.js': reach,
  })
  const talk = new FakeRoom()
  const rest = globalThis.fetch
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    const answer = talk.answer(init?.method ?? 'GET', String(input), init?.body && JSON.parse(String(init.body)))
    return answer ? Promise.resolve(answer) : rest(input, init)
  })
  renderApp(path)
  return mock
}

describe('a page of a bot beside the conversation', () => {
  const sent: { action: string; target: string; pass: string }[] = []
  beforeEach(() => {
    sent.length = 0
    vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(function (this: HTMLFormElement) {
      sent.push({ action: this.action, target: this.target, pass: String(new FormData(this).get('pass')) })
    })
  })
  afterEach(() => vi.restoreAllMocks())

  it('opens in a frame for its person in charge, with the pass in a form', async () => {
    open('/rooms/r-1?details')
    const views = await screen.findByRole('navigation', { name: 'Beside the conversation' })
    expect(within(views).queryByRole('link', { name: /Screen/ })).toBeNull()
    fireEvent.click(within(views).getByRole('link', { name: 'Orders · Clerk' }))
    const frame = await screen.findByTitle<HTMLIFrameElement>('Orders')
    await waitFor(() => expect(sent).toEqual([{ action: address, target: frame.name, pass: 'p-1' }]))
    expect(frame.getAttribute('sandbox')).not.toContain('allow-top-navigation')
    expect(frame).not.toHaveAttribute('referrerpolicy') // see BotPageFrame
    expect(screen.getByText(/By Clerk, not by Ahoy/)).toBeInTheDocument()
    expect(document.querySelector('form[action*="enter"]')).toBeNull()
  })

  it('asks for another pass to load it again', async () => {
    const { calls } = open('/rooms/r-1?details=bot/w-1/orders')
    await waitFor(() => expect(sent).toHaveLength(1))
    fireEvent.click(screen.getByRole('button', { name: 'Load Orders again' }))
    await waitFor(() => expect(sent).toHaveLength(2))
    expect(calls.filter((c) => c === opens)).toHaveLength(2)
  })

  it('is not there for anyone else, who does not ask for it either', async () => {
    const { calls } = open('/rooms/r-1?details', { mine: false })
    await screen.findByRole('complementary', { name: 'Details' })
    await screen.findAllByText('Clerk')
    expect(screen.queryByRole('navigation', { name: 'Beside the conversation' })).toBeNull()
    expect(calls).not.toContain('GET /api/v1/workspaces/w-1/setup')
  })

  it('waits for an address that does not answer yet, and asks for the pass then', async () => {
    let answers = false
    const reach = () => {
      if (!answers) throw new TypeError('Failed to fetch')
      return new Response('')
    }
    const { calls } = open('/rooms/r-1?details=bot/w-1/orders', { reach })
    expect(await screen.findByText(/does not answer yet/)).toBeInTheDocument()
    expect(calls).not.toContain(opens)
    answers = true
    await waitFor(() => expect(sent).toHaveLength(1), { timeout: 4500 })
  })

  it('waits while the bot is off', async () => {
    const { calls } = open('/rooms/r-1?details=bot/w-1/orders', { on: false })
    expect(await screen.findByText(/Clerk is off or starting/)).toBeInTheDocument()
    expect(screen.queryByTitle('Orders')).toBeNull()
    expect(calls).not.toContain(opens)
  })
})
