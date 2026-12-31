import { useLayoutEffect, useState, type ReactNode } from 'react'
import { parsePath, Router, UNSAFE_createBrowserHistory as createBrowserHistory } from 'react-router-dom'

import { isNarrow } from '@/lib/media'
import { begin, follow, isSection, move, watchPhone, type Place } from '@/lib/motion'

/**
 * The history of the browser, where the sections of a phone are fixed: each takes the place of the one before, at the
 * bottom, so there is nothing to go back to from any of them. What was open over it is left first.
 */
function createHistory(inside: (at: { pathname?: string; search?: string }) => Place) {
  const history = createBrowserHistory({ window, v5Compat: true })
  const { push, replace } = history
  let next: Parameters<typeof replace> | undefined
  const fixed =
    (go: typeof push): typeof push =>
    (to, state) => {
      if (!isNarrow() || !isSection(inside(typeof to === 'string' ? parsePath(to) : to).pathname)) return go(to, state)
      // The router counts here the entries under this one, also when the page is loaded again.
      const under = (window.history.state as { idx?: number } | null)?.idx ?? 0
      if (!under) return replace(to, state)
      const leaving = !!next
      next = [to, state]
      if (!leaving) history.go(-under)
    }
  history.push = fixed(push)
  history.replace = fixed(replace)
  /** At the bottom, puts there the section that was asked for. */
  const settle = () => {
    const to = next
    next = undefined
    if (to) replace(...to)
    return !!to
  }
  return { history, settle }
}

/** BrowserRouter, which draws the new page at once and gives no place to move from one to the other. */
export function MovingRouter({ basename, children }: { basename: string; children: ReactNode }) {
  const [inside] = useState(() => ({ pathname = '/', search = '' }: { pathname?: string; search?: string }): Place => ({
    pathname: (basename !== '/' && pathname.startsWith(basename) ? pathname.slice(basename.length) : pathname) || '/',
    search,
  }))
  const [{ history, settle }] = useState(() => createHistory(inside))
  const [now, setNow] = useState({ action: history.action, location: history.location })

  useLayoutEffect(() => watchPhone(), [])
  useLayoutEffect(() => {
    let { key } = history.location
    let shown = inside(history.location)
    begin(key, shown)
    return history.listen(({ action, location }) => {
      const now = inside(location)
      follow(action, key, location.key, now)
      key = location.key
      // Only on its way to a section: it is not shown.
      if (action === 'POP' && settle()) return
      const before = shown
      shown = now
      move(before, now, action === 'POP', () => setNow({ action, location }))
    })
  }, [history, settle, inside])

  return (
    <Router basename={basename} location={now.location} navigationType={now.action} navigator={history}>
      {children}
    </Router>
  )
}
