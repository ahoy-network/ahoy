import { useSyncExternalStore } from 'react'

import { AHOY, coloursOf, themeOf } from '@/lib/themes'

// How Ahoy looks: light or dark, which is the system's unless the person chose
// one on this device, and the theme, which is of the person. This device keeps
// the name of the theme only to open with it.

export type Mode = 'light' | 'dark'

const MODE = 'ahoy.theme'
const THEME = 'ahoy.palette'
const query = () => window.matchMedia?.('(prefers-color-scheme: dark)')

/** What the person chose on this device, or nothing to follow the system. */
function chosen(): Mode | null {
  const saved = localStorage.getItem(MODE)
  return saved === 'light' || saved === 'dark' ? saved : null
}

/** Light or dark, now. */
export function currentMode(): Mode {
  return chosen() ?? (query()?.matches ? 'dark' : 'light')
}

/** The name of the theme in use now. */
export const currentTheme = () => localStorage.getItem(THEME) ?? AHOY.id

const listeners = new Set<() => void>()

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

export const useMode = () => useSyncExternalStore(subscribe, currentMode)
export const useChosenMode = () => useSyncExternalStore(subscribe, chosen)
export const useTheme = () => useSyncExternalStore(subscribe, currentTheme)

const NAMES = Object.keys(coloursOf(AHOY.light, false))

function paint() {
  const mode = currentMode()
  const theme = themeOf(currentTheme())
  const root = document.documentElement
  root.classList.toggle('dark', mode === 'dark')
  // The colours of Ahoy are those of index.css.
  NAMES.forEach((name) => root.style.removeProperty(name))
  if (theme !== AHOY) Object.entries(coloursOf(theme[mode], mode === 'dark')).forEach(([name, colour]) => root.style.setProperty(name, colour))
  // What the phone paints around the page.
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', theme[mode].background)
  listeners.forEach((l) => l())
}

function keep(key: string, value: string | null) {
  if (value) localStorage.setItem(key, value)
  else localStorage.removeItem(key)
  paint()
}

/** Paints the page and follows the system while the person has not chosen. */
export function startTheme(): void {
  paint()
  query()?.addEventListener('change', paint)
}

/** Keeps light or dark on this device, or follows the system again. */
export const chooseMode = (mode: Mode | null): void => keep(MODE, mode)

export const toggleMode = () => chooseMode(currentMode() === 'dark' ? 'light' : 'dark')

/** Paints with a theme. Saving it for the person is of useThemeChoice. */
export function showTheme(id: string): void {
  if (id !== currentTheme()) keep(THEME, id)
}
