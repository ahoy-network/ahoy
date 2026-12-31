import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import type { Panel, Room } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { FakeRoom } from '@/test/room'
import { choose, json, makeMe, mockFetch, renderApp } from '@/test/utils'

const today: Panel = { source: 's-1', page: 'today', name: 'Bookings of today', connector: 'Bookings', shown: true, guests: false }
const other: Panel = { ...today, page: 'past', name: 'Past bookings', shown: false }
const address = 'https://today-1-abc.bots.test/'
const at = '/api/v1/rooms/r-1/panels'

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
  agents: 0,
  created_at: '2026-01-01T00:00:00Z',
} as unknown as Room

const list = (...items: unknown[]) => json({ items, page: { limit: 50, offset: 0, total: items.length } })
const seen = (token = 't-1') => json({ address, token, expires_in: 300, viewer: { id: 'u-1', name: 'Ann' } })

function open(path: string, panels: Panel[], more: Parameters<typeof mockFetch>[0] = {}) {
  vi.stubGlobal('EventSource', FakeEventSource)
  const mock = mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:room:read', 'ahoy:room:write', 'ahoy:message:send', 'ahoy:team:read'] })),
    'GET /api/v1/rooms/r-1': json(launch),
    'GET /api/v1/rooms/r-1/members?limit=200&offset=0': list(),
    [`GET ${at}`]: json({ items: panels }),
    [`POST ${at}/s-1/today/open`]: () => seen(),
    ...more,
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

/** What the page inside of the frame says. */
const say = (frame: HTMLIFrameElement, data: unknown, origin = 'https://today-1-abc.bots.test', source: Window | null = frame.contentWindow) =>
  fireEvent(window, new MessageEvent('message', { data, origin, source }))

describe('panels', () => {
  it('opens beside the conversation and says whose it is', async () => {
    open('/rooms/r-1?details', [today, other])
    const views = await screen.findByRole('navigation', { name: 'Beside the conversation' })
    expect(within(views).queryByRole('link', { name: 'Past bookings' })).toBeNull()
    fireEvent.click(within(views).getByRole('link', { name: 'Bookings of today' }))
    const frame = await screen.findByTitle<HTMLIFrameElement>('Bookings of today')
    expect(frame.src).toBe(address)
    expect(frame.getAttribute('sandbox')).not.toContain('allow-top-navigation')
    expect(screen.getByText(/by Bookings, not by Ahoy/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /whole page/ })).toHaveAttribute('href', '/rooms/r-1/panels/s-1/today')
  })

  it('has nothing to enlarge on a phone, where it already fills the screen', async () => {
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: true, media, addEventListener: () => {}, removeEventListener: () => {} }))
    open('/rooms/r-1?details=s-1/today', [today])
    await screen.findByTitle('Bookings of today')
    expect(screen.getByText(/by Bookings, not by Ahoy/)).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /whole page|beside the conversation/ })).toBeNull()
  })

  it('tells who looks only to the panel', async () => {
    const { calls } = open('/rooms/r-1/panels/s-1/today', [today])
    const frame = await screen.findByTitle<HTMLIFrameElement>('Bookings of today')
    const told = vi.spyOn(frame.contentWindow!, 'postMessage').mockImplementation(() => {})
    const asked = () => calls.filter((c) => c === `POST ${at}/s-1/today/open`).length
    expect(asked()).toBe(1)

    say(frame, { type: 'ahoy:who' }, 'https://evil.test')
    say(frame, { type: 'ahoy:who' }, undefined, window)
    say(frame, null)
    expect(asked()).toBe(1)

    say(frame, { type: 'ahoy:ready' })
    expect(told).toHaveBeenCalledWith({ type: 'ahoy:theme', theme: 'light' }, 'https://today-1-abc.bots.test')
    say(frame, { type: 'ahoy:who' })
    await waitFor(() =>
      expect(told).toHaveBeenCalledWith(
        { type: 'ahoy:viewer', token: 't-1', expires_in: 300, viewer: { id: 'u-1', name: 'Ann' } },
        'https://today-1-abc.bots.test',
      ),
    )
  })

  it('waits for an address that does not answer yet, and says so', async () => {
    let ready = false
    open('/rooms/r-1/panels/s-1/today', [today], {
      [`GET ${address}.ahoy/panel.js`]: () => (ready ? new Response('') : Promise.reject(new TypeError('no certificate'))),
    })
    expect(await screen.findByText(/does not answer yet/)).toBeInTheDocument()
    expect(screen.queryByTitle('Bookings of today')).toBeNull()
    ready = true
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    const frame = await screen.findByTitle('Bookings of today')
    expect(screen.queryByText(/does not answer yet/)).toBeNull()
    fireEvent.load(frame)
    expect(screen.queryByText('Opening…')).toBeNull()
  })

  it('says so when it is not there', async () => {
    open('/rooms/r-1/panels/s-1/past', [today, other])
    expect(await screen.findByText(/This panel is not in the channel/)).toBeInTheDocument()
  })

  it('is shown by whoever manages the channel, and to whom', async () => {
    const { fetch, calls } = open('/rooms/r-1/settings', [other], {
      [`PUT ${at}/s-1/past`]: json({ ...other, shown: true, guests: true }),
      [`POST ${at}/s-1/past/open`]: () => seen(),
    })
    const who = await screen.findByRole('combobox', { name: 'Past bookings' })
    await choose(who, 'Members and guests')
    expect(await screen.findByText(/Everyone here opens it beside/)).toBeInTheDocument()
    const sent = fetch.mock.calls.find(([, init]) => init?.method === 'PUT')?.[1]?.body
    expect(JSON.parse(sent as string)).toEqual({ shown: true, guests: true })
    // Its address is ready before anyone opens it.
    await waitFor(() => expect(calls).toContain(`GET ${address}.ahoy/panel.js`))
  })
})
