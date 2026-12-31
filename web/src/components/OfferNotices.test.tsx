import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { json, makeMe, mockFetch, noPush, renderApp } from '@/test/utils'

function phone({ push = true } = {}) {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: query.includes('coarse') || query.includes('max-width'), addEventListener: () => {}, removeEventListener: () => {} }))
  const pushManager = {
    getSubscription: async () => null,
    subscribe: async () => ({ toJSON: () => ({ endpoint: 'https://push.test/1', keys: { p256dh: 'p', auth: 'a' } }) }),
  }
  const worker = Object.assign(new EventTarget(), { register: async () => ({}), ready: Promise.resolve({ pushManager }), getRegistration: async () => undefined })
  vi.stubGlobal('navigator', { userAgent: 'iPhone', maxTouchPoints: 5, ...(push && { serviceWorker: worker }) })
  const ask = vi.fn(async () => 'granted')
  if (push) {
    vi.stubGlobal('PushManager', class {})
    vi.stubGlobal('Notification', { permission: 'default', requestPermission: ask })
  }
  const api = mockFetch({
    'GET /api/v1/me': json(makeMe()),
    'GET /api/v1/push': noPush,
    'POST /api/v1/push/devices': json({ id: 'd-1', name: 'iPhone', created_at: '', seen_at: '' }, 201),
  })
  return { api, ask }
}

describe('offering notices on a phone', () => {
  it('turns them on from a tap, and does not offer them again', async () => {
    const { api, ask } = phone()
    renderApp('/chats')
    const on = await screen.findByRole('button', { name: 'Turn on notifications' })
    await waitFor(() => expect(on).toBeEnabled())
    await userEvent.click(on)
    await waitFor(() => expect(on).not.toBeInTheDocument())
    expect(ask).toHaveBeenCalled()
    expect(api.calls).toContain('POST /api/v1/push/devices')
    expect(localStorage.getItem('ahoy.push')).toBe('d-1')
  })

  it('takes a no', async () => {
    phone()
    const { unmount } = renderApp('/chats')
    await userEvent.click(await screen.findByRole('button', { name: 'Not now' }))
    unmount()
    renderApp('/chats')
    await screen.findByRole('navigation', { name: 'Sections' })
    expect(screen.queryByRole('button', { name: 'Turn on notifications' })).not.toBeInTheDocument()
  })

  it('says how to install it first where only the installed app can', async () => {
    phone({ push: false })
    renderApp('/chats')
    expect(await screen.findByText(/An iPhone only notifies from the installed app/)).toBeInTheDocument()
  })
})
