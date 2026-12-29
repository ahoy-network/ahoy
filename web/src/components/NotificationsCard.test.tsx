import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Push } from '@/lib/api'
import { nameHere } from '@/lib/push'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const KEY = 'AQID' // what the server says, and the bytes 1, 2, 3
const phone = { id: 'd-1', name: 'iPhone', created_at: '2026-01-01T00:00:00Z', seen_at: '2026-01-01T00:00:00Z' }

/** A browser with a service of notices, as far as Ahoy uses it. */
function browser(answer: NotificationPermission, { key = [1, 2, 3], subscribed = false } = {}) {
  const make = (bytes: number[]) => ({
    options: { applicationServerKey: new Uint8Array(bytes).buffer },
    toJSON: () => ({ endpoint: 'https://push.test/1', keys: { p256dh: 'p', auth: 'a' } }),
    unsubscribe: vi.fn(async () => {
      current = null
      return true
    }),
  })
  let current: ReturnType<typeof make> | null = subscribed ? make(key) : null
  const first = current
  const pushManager = {
    getSubscription: async () => current,
    subscribe: vi.fn(async () => (current = make([1, 2, 3]))),
  }
  const worker = Object.assign(new EventTarget(), {
    register: vi.fn(async () => ({})),
    ready: Promise.resolve({ pushManager }),
    getRegistration: async () => ({ pushManager }),
  })
  vi.stubGlobal('navigator', { userAgent: 'iPhone', maxTouchPoints: 5, standalone: true, serviceWorker: worker })
  vi.stubGlobal('PushManager', class {})
  const permission = { permission: 'default' as NotificationPermission, requestPermission: vi.fn(async () => (permission.permission = answer)) }
  vi.stubGlobal('Notification', permission)
  return { worker, pushManager, permission, first, current: () => current }
}

function serve(devices: Push['devices'] = [], routes: Parameters<typeof mockFetch>[0] = {}) {
  const state: Push = { public_key: KEY, preferences: { direct: true, mentions: true, waiting: true }, devices }
  const api = mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions: [] })),
    'GET /api/v1/push': () => json(state),
    'POST /api/v1/push/devices': () => {
      state.devices = [phone]
      return json(phone, 201)
    },
    'PUT /api/v1/push/devices/d-1': json(phone),
    'DELETE /api/v1/push/devices/d-1': () => {
      state.devices = []
      return new Response(null, { status: 204 })
    },
    'POST /api/v1/push/devices/d-1/test': () => new Response(null, { status: 204 }),
    'PUT /api/v1/push/preferences': () => new Response(null, { status: 204 }),
    ...routes,
  })
  const sent = (key: string) => {
    const call = api.fetch.mock.calls.find(([path, init]) => `${init?.method ?? 'GET'} ${String(path)}` === key)
    return call && (JSON.parse(String(call[1]?.body)) as unknown)
  }
  return { ...api, state, sent }
}

const card = () => screen.findByRole('region', { name: 'Notifications' })
const here = () => screen.findByRole('switch', { name: 'On this device' })

describe('Notifications', () => {
  it('asks for permission, registers this browser and lets one choose', async () => {
    const b = browser('granted')
    const api = serve()
    renderApp('/me')
    expect(await here()).not.toBeChecked()
    expect(screen.queryByRole('switch', { name: 'Direct messages' })).not.toBeInTheDocument()

    await userEvent.click(await here())
    await waitFor(async () => expect(await here()).toBeChecked())
    expect(b.pushManager.subscribe).toHaveBeenCalledWith({ userVisibleOnly: true, applicationServerKey: KEY })
    expect(api.sent('POST /api/v1/push/devices')).toEqual({ name: 'iPhone', endpoint: 'https://push.test/1', p256dh: 'p', auth: 'a' })
    expect(within(await card()).getByText('iPhone (this one)')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('switch', { name: 'Mentions and replies' }))
    await waitFor(() =>
      expect(api.sent('PUT /api/v1/push/preferences')).toEqual({ direct: true, mentions: false, waiting: true }),
    )
    await userEvent.click(await here())
    await waitFor(async () => expect(await here()).not.toBeChecked())
    expect(b.current()).toBeNull()
    expect(localStorage.getItem('ahoy.push')).toBeNull()
  })

  it('says what to do when they are blocked', async () => {
    browser('denied')
    const api = serve()
    renderApp('/me')
    await userEvent.click(await here())
    expect(await screen.findByText(/They are blocked for Ahoy/)).toBeInTheDocument()
    expect(api.calls).not.toContain('POST /api/v1/push/devices')
  })

  it('sends an iPhone to install Ahoy first', async () => {
    vi.stubGlobal('navigator', { userAgent: 'iPhone', maxTouchPoints: 5 })
    serve()
    renderApp('/me')
    expect(await card()).toHaveTextContent(/Install Ahoy first/)
    expect(screen.queryByRole('switch', { name: 'On this device' })).not.toBeInTheDocument()
  })

  it('renews this browser when Ahoy opens, with another address if the key changed', async () => {
    const b = browser('granted', { key: [9], subscribed: true })
    b.permission.permission = 'granted'
    localStorage.setItem('ahoy.push', 'd-1')
    const api = serve([phone])
    renderApp('/me')
    await waitFor(() => expect(api.calls).toContain('PUT /api/v1/push/devices/d-1'))
    expect(b.first?.unsubscribe).toHaveBeenCalled()
    expect(b.pushManager.subscribe).toHaveBeenCalledOnce()
  })

  it('stays off when it was turned off from another device', async () => {
    const b = browser('granted', { subscribed: true })
    b.permission.permission = 'granted'
    localStorage.setItem('ahoy.push', 'd-1')
    serve([], { 'PUT /api/v1/push/devices/d-1': json({ error: { code: 'NOT_FOUND', message: 'device not found' } }, 404) })
    renderApp('/me')
    await waitFor(() => expect(b.current()).toBeNull())
    expect(localStorage.getItem('ahoy.push')).toBeNull()
    expect(await here()).not.toBeChecked()
  })

  it('opens what one touched in the page that is there', async () => {
    const b = browser('granted')
    serve()
    renderApp('/me')
    await card()
    vi.stubGlobal('location', { ...window.location, origin: 'https://ahoy.test', pathname: '/s/acme/me', assign: vi.fn() })
    const say = (open: string) => act(() => void b.worker.dispatchEvent(new MessageEvent('message', { data: { open } })))
    say('https://evil.test/s/acme/me')
    expect(window.location.assign).not.toHaveBeenCalled()
    say('https://ahoy.test/s/other/dms/1?thread=2')
    expect(window.location.assign).toHaveBeenCalledWith('/s/other/dms/1?thread=2')
    say('https://ahoy.test/s/acme/nowhere')
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Notifications' })).not.toBeInTheDocument())
    expect(window.location.assign).toHaveBeenCalledOnce()
  })

  it.each([
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/149.0 Safari/537.36', 0, 'Chrome on Mac'],
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Version/18.4 Safari/605.1.15', 5, 'iPad'],
    ['Mozilla/5.0 (Linux; Android 15) Chrome/149.0 Mobile Safari/537.36', 5, 'Chrome on Android'],
    ['Mozilla/5.0 (Windows NT 10.0) Chrome/149.0 Safari/537.36 Edg/149.0', 0, 'Edge on Windows'],
  ])('calls %s by its name', (userAgent, maxTouchPoints, name) => {
    expect(nameHere({ userAgent, maxTouchPoints } as Navigator)).toBe(name)
  })
})
