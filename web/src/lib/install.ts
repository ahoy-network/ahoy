import { useSyncExternalStore } from 'react'

/** What Chrome and Edge give a page that may be installed. Other browsers have nothing like it. */
interface Offer extends Event {
  prompt: () => Promise<unknown>
}

let offer: Offer | undefined
let installed = false
const listeners = new Set<() => void>()

function changed() {
  listeners.forEach((listener) => listener())
}

/** Listens from the start: the browser makes its offer once, on any page. */
export function startInstall(): void {
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault() // it is offered in the settings, not over the conversation
    offer = e as Offer
    changed()
  })
  window.addEventListener('appinstalled', () => {
    offer = undefined
    installed = true
    changed()
  })
}

/** Opens the browser's own question. An offer is good once. */
export async function install(): Promise<void> {
  const now = offer
  offer = undefined
  changed()
  await now?.prompt()
}

/** Whether this page is the installed app. Only Safari has `standalone`. */
function isApp(): boolean {
  return (
    (window.matchMedia?.('(display-mode: standalone)').matches ?? false) ||
    (navigator as { standalone?: boolean }).standalone === true
  )
}

/** How one installs Ahoy here: with a button, from Share on an iPhone or iPad, or from the menu of the browser. */
export type Way = 'button' | 'share' | 'menu'

function wayToInstall(): Way | undefined {
  if (installed || isApp()) return undefined
  if (offer) return 'button'
  const { userAgent, maxTouchPoints } = navigator
  // An iPad says that it is a Mac, and no Mac has a touch screen.
  if (/iPhone|iPad|iPod/.test(userAgent) || (/Macintosh/.test(userAgent) && maxTouchPoints > 1)) return 'share'
  return /Android/.test(userAgent) ? 'menu' : undefined
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** Nothing when it is installed, or when this browser cannot. */
export const useWayToInstall = () => useSyncExternalStore(subscribe, wayToInstall)
