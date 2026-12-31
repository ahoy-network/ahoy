import { useSyncExternalStore } from 'react'

// The colour scheme: the system's unless the person chose one on this device.

export type Theme = 'light' | 'dark'

const KEY = 'ahoy.theme'
const query = () => window.matchMedia?.('(prefers-color-scheme: dark)')

/** What the person chose on this device, or nothing to follow the system. */
function chosen(): Theme | null {
  const saved = localStorage.getItem(KEY)
  return saved === 'light' || saved === 'dark' ? saved : null
}

/** The scheme in use now. */
export function currentTheme(): Theme {
  return chosen() ?? (query()?.matches ? 'dark' : 'light')
}

// --bg-main of each scheme, for what the phone paints around the page.
const AROUND: Record<Theme, string> = { light: '#ffffff', dark: '#151618' }

const listeners = new Set<() => void>()

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

export const useTheme = () => useSyncExternalStore(subscribe, currentTheme)
export const useChosenTheme = () => useSyncExternalStore(subscribe, chosen)

function paint() {
  const theme = currentTheme()
  document.documentElement.classList.toggle('dark', theme === 'dark')
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', AROUND[theme])
  listeners.forEach((l) => l())
}

/** Paints the page and follows the system while the person has not chosen. */
export function startTheme(): void {
  paint()
  query()?.addEventListener('change', paint)
}

/** Keeps a scheme on this device, or follows the system again. */
export function chooseTheme(theme: Theme | null): void {
  if (theme) localStorage.setItem(KEY, theme)
  else localStorage.removeItem(KEY)
  paint()
}

export const toggleTheme = () => chooseTheme(currentTheme() === 'dark' ? 'light' : 'dark')
