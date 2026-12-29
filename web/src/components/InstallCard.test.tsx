import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { InstallCard } from '@/components/InstallCard'
import { startInstall } from '@/lib/install'

const IPHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 18_4 like Mac OS X) AppleWebKit/605.1.15 Version/18.4 Mobile Safari/604.1'
const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.4 Safari/605.1.15'
const ANDROID = 'Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/149.0 Mobile Safari/537.36'

function on(userAgent: string, { touch = 0, app = false } = {}) {
  vi.stubGlobal('navigator', { userAgent, maxTouchPoints: touch, standalone: app })
}

const section = () => screen.queryByRole('region', { name: 'Install Ahoy' })

describe('InstallCard', () => {
  it.each([
    ['an iPhone', IPHONE, 5, /Tap Share/],
    ['an iPad, which says it is a Mac', MAC, 5, /Tap Share/],
    ['Android without an offer', ANDROID, 5, /menu of the browser/],
  ])('says how on %s', (_, agent, touch, text) => {
    on(agent, { touch })
    render(<InstallCard />)
    expect(section()).toHaveTextContent(text)
    expect(screen.queryByRole('button', { name: 'Install' })).not.toBeInTheDocument()
  })

  it('is not there on a computer that offers nothing, nor in the app itself', () => {
    on(MAC)
    const { unmount } = render(<InstallCard />)
    expect(section()).not.toBeInTheDocument()
    unmount()
    on(IPHONE, { touch: 5, app: true })
    render(<InstallCard />)
    expect(section()).not.toBeInTheDocument()
  })

  it('asks once with the offer of the browser, and goes when it is installed', async () => {
    on(ANDROID, { touch: 5 })
    startInstall()
    render(<InstallCard />)
    const prompt = vi.fn(async () => {})
    const offer = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), { prompt })
    act(() => void window.dispatchEvent(offer))
    expect(offer.defaultPrevented).toBe(true)
    await userEvent.click(screen.getByRole('button', { name: 'Install' }))
    expect(prompt).toHaveBeenCalledOnce()
    expect(screen.queryByRole('button', { name: 'Install' })).not.toBeInTheDocument()
    expect(section()).toHaveTextContent(/menu of the browser/)
    act(() => void window.dispatchEvent(new Event('appinstalled')))
    expect(section()).not.toBeInTheDocument()
  })
})
