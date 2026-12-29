// The colour scheme: the system's unless the person chose one on this device.

export type Theme = 'light' | 'dark'

const KEY = 'ahoy.theme'
const query = () => window.matchMedia?.('(prefers-color-scheme: dark)')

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

function paint() {
  const theme = currentTheme()
  document.documentElement.classList.toggle('dark', theme === 'dark')
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', AROUND[theme])
}

/** Paints the page and follows the system while the person has not chosen. */
export function startTheme(): void {
  paint()
  query()?.addEventListener('change', paint)
}

/** Keeps the other scheme on this device. */
export function toggleTheme(): Theme {
  const next: Theme = currentTheme() === 'dark' ? 'light' : 'dark'
  localStorage.setItem(KEY, next)
  paint()
  return next
}
