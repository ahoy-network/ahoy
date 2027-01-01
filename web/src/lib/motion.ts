import { flushSync } from 'react-dom'

import { isNarrow } from '@/lib/media'

/** The sections of the bar of a phone. Nothing is under them. */
const SECTIONS = ['/chats', '/messages', '/activity']

export const isSection = (pathname: string) => SECTIONS.includes(pathname)

/** Where a phone has its bottom bar: the sections, and the lists that open over them. Anything else fills the screen. */
export const TOP = [
  ...SECTIONS,
  '/rooms',
  '/admin',
  '/admin/invitations',
  '/admin/members',
  '/admin/bots',
  '/admin/tools',
  '/admin/connectors',
  '/admin/machines',
]

export const PANELS = ['thread', 'exchange', 'details']
const EDGE = 40 // pixels from the side where a phone has its own gesture to go back
const RECENT = 1_000 // milliseconds

export interface Place {
  pathname: string
  search: string
}

const hasPanel = (search: string) => {
  const params = new URLSearchParams(search)
  return PANELS.some((p) => params.has(p))
}

/** How many screens there may be under this one: a list goes over a section, and what is opened from either, over both. */
function depth({ pathname, search }: Place): number {
  const page = pathname === '/' || isSection(pathname) ? 0 : TOP.includes(pathname) ? 1 : 2
  return page + (hasPanel(search) ? 1 : 0)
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
  // The bar is in both, so only what is under it moves.
  root.toggleAttribute('data-bar-stays', TOP.includes(from.pathname) && TOP.includes(to.pathname))
  const moving = document.startViewTransition(() => flushSync(show))
  // One that is cut by the next only skips its movement.
  moving.ready.catch(() => {})
  void moving.finished.catch(() => {}).then(() => {
    if (current !== moving) return
    delete root.dataset.way
    root.removeAttribute('data-bar-stays')
  })
  current = moving
}

// The entries of the history that this page knows, the first one at the bottom.
let entries: { key: string; address: string }[] = []
let alone = false

/** Starts from the place where the page was loaded. What is under it is not known. */
export function begin(key: string, place: Place): void {
  entries = [{ key, address: place.pathname + place.search }]
  alone = window.history.length === 1
  left.clear()
}

/** Follows the history: each change of it goes through here. */
export function follow(action: 'PUSH' | 'REPLACE' | 'POP', before: string, key: string, place: Place): void {
  const entry = { key, address: place.pathname + place.search }
  const known = entries.findIndex((e) => e.key === (action === 'POP' ? key : before))
  if (action === 'POP') {
    // One of before the page was loaded again: what is under it is not known.
    if (known < 0) entries = [entry]
  } else entries = [...entries.slice(0, action === 'PUSH' ? known + 1 : Math.max(known, 0)), entry]
}

const under = (key: string) => entries.slice(0, Math.max(entries.findIndex((e) => e.key === key), 0))

/** Whether there is nothing at all under an entry, as when a notification opened Ahoy: the phone has nowhere to go back. */
export const isLast = (key: string) => alone && entries[0]?.key === key

/** Where one goes back from a place with nothing under it. */
export function above({ pathname, search }: Place): string | undefined {
  const params = new URLSearchParams(search)
  if (PANELS.some((p) => params.has(p))) return pathname
  if (pathname.startsWith('/admin/connectors/')) return '/admin/connectors'
  return isSection(pathname) ? undefined : '/chats'
}

/** The section of the bottom bar that a screen was opened from. */
export const sectionUnder = (key: string) =>
  under(key)
    .map((e) => new URL(e.address, 'http://ahoy').pathname)
    .filter(isSection)
    .at(-1)

/** The section of the bar that a place is in. */
export const barOf = (key: string, pathname: string) => (isSection(pathname) ? pathname : (sectionUnder(key) ?? '/chats'))

/** The state of a link of the bar: the section opens as it was left. */
export const RESUME = { resume: true }
export type Resume = typeof RESUME

// What was open in each section when it was left for another, the first one at the bottom.
const left = new Map<string, string[]>()

/** Keeps what is open in a section, to find it there again. */
export function leave(key: string): void {
  const at = entries.findIndex((e) => e.key === key)
  const open = entries.slice(0, at + 1).map((e) => e.address)
  const last = open.at(-1)
  if (!last) return
  const path = (address: string) => new URL(address, 'http://ahoy').pathname
  // Loaded in the middle, as by a notification, what is under it is not known.
  left.set(barOf(key, path(last)), isSection(path(open[0]!)) ? open : ['/chats', ...open])
}

/** What was open in a section, or nothing if it was not left with anything. */
export const leftIn = (section: string) => left.get(section)

/** The place right under an entry. */
export const cameFrom = (key: string) => under(key).at(-1)?.address

/** How many entries there are from one back to the last time a place was open under it. */
export function stepsTo(key: string, address: string): number | undefined {
  const all = under(key)
  const at = all.map((e) => e.address).lastIndexOf(address)
  return at < 0 ? undefined : all.length - at
}

const isTop = (address: string) => {
  const { pathname, search } = new URL(address, 'http://ahoy')
  return (pathname === '/' || TOP.includes(pathname)) && !hasPanel(search)
}

/** The last section or list that was open under an entry. */
export const topUnder = (key: string) => under(key).filter((e) => isTop(e.address)).at(-1)?.address
