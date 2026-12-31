import { flushSync } from 'react-dom'

import { isNarrow } from '@/lib/media'

/** What a phone reaches from its bottom bar; anything else fills the screen and goes back. */
export const TOP = [
  '/chats',
  '/team',
  '/activity',
  '/rooms',
  '/me',
  '/inbox',
  '/admin',
  '/admin/invitations',
  '/admin/members',
  '/admin/bots',
  '/admin/machines',
]
// Beside some of those, among the same tabs.
const BESIDE = ['/connections', '/admin/connectors']

export const PANELS = ['thread', 'exchange', 'details']
const EDGE = 40 // pixels from the side where a phone has its own gesture to go back
const RECENT = 1_000 // milliseconds

export interface Place {
  pathname: string
  search: string
}

/** How many screens there are under this one. */
function depth({ pathname, search }: Place): number {
  const params = new URLSearchParams(search)
  const page = pathname === '/' || TOP.includes(pathname) || BESIDE.includes(pathname) ? 0 : 1
  return page + (PANELS.some((p) => params.has(p)) ? 1 : 0)
}

/** Whether going from one place to another opens a screen over it, leaves one, or neither. */
export function way(from: Place, to: Place): 'in' | 'out' | undefined {
  const more = depth(to) - depth(from)
  return more > 0 ? 'in' : more < 0 ? 'out' : undefined
}

export const isStill = () => window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false

let edge = 0
let drawn = false
let current: ViewTransition | undefined

/** Notices when the phone has already moved the page by itself, as with a finger from its side. */
export function watchPhone(): () => void {
  const onTouch = (e: TouchEvent) => {
    const x = e.touches[0]?.clientX ?? EDGE
    edge = x < EDGE || x > window.innerWidth - EDGE ? Date.now() : 0
  }
  const onPop = (e: PopStateEvent) => {
    drawn = e.hasUAVisualTransition || Date.now() - edge < RECENT
  }
  // A button near the side is not that gesture.
  const onClick = () => (edge = 0)
  const passive = { capture: true, passive: true }
  window.addEventListener('touchstart', onTouch, passive)
  window.addEventListener('touchmove', onEdge, passive)
  window.addEventListener('click', onClick, true)
  window.addEventListener('popstate', onPop, true)
  return () => {
    window.removeEventListener('touchstart', onTouch, true)
    window.removeEventListener('touchmove', onEdge, true)
    window.removeEventListener('click', onClick, true)
    window.removeEventListener('popstate', onPop, true)
  }
}

/** A slow finger from the side is still on its way. */
function onEdge(): void {
  if (edge) edge = Date.now()
}

/** Shows another place. On a phone a screen slides over the one it came from, and back. */
export function move(from: Place, to: Place, popped: boolean, show: () => void): void {
  const already = popped && drawn
  drawn = false
  const which = way(from, to)
  if (!which || already || !isNarrow() || isStill() || !document.startViewTransition) return show()
  const root = document.documentElement
  root.dataset.way = which
  const moving = document.startViewTransition(() => flushSync(show))
  // One that is cut by the next only skips its movement.
  moving.ready.catch(() => {})
  void moving.finished.catch(() => {}).then(() => {
    if (current === moving) delete root.dataset.way
  })
  current = moving
}

// Which place each entry of the history was opened from.
const from = new Map<string, string>()

export const cameFrom = (key: string) => from.get(key)
/** The activity, as it was, when a place was opened from it. */
export const cameFromActivity = (key: string) => {
  const place = from.get(key)
  return place?.startsWith('/activity') ? place : undefined
}
export const remember = (key: string, place: Place) => from.set(key, place.pathname + place.search)
