import { useLayoutEffect, useState, type ReactNode } from 'react'
import { parsePath, Router, UNSAFE_createBrowserHistory as createBrowserHistory } from 'react-router-dom'

import { isNarrow } from '@/lib/media'
import { barOf, begin, follow, isSection, leave, leftIn, move, watchPhone, type Place, type Resume } from '@/lib/motion'

type To = Parameters<ReturnType<typeof createBrowserHistory>['push']>[0]

/**
 * The history of the browser, where the sections of a phone are fixed: each takes the place of the one before, at the
 * bottom, so there is nothing to go back to from any of them. What was open over it is left first, and comes back with
 * its section.
 */
function createHistory(basename: string, inside: (at: { pathname?: string; search?: string }) => Place) {
  const history = createBrowserHistory({ window, v5Compat: true })
  const { push, replace } = history
  let next: To[] | undefined
  // While a section is put in its place, only the last of its screens is shown.
  let quiet = false
  // Going from one section to another, which is there at once.
  let changes = false

  const put = ([bottom, ...over]: To[]) => {
    quiet = over.length > 0
    replace(bottom!)
    over.forEach((to, i) => {
      quiet = i < over.length - 1
      push(to)
    })
    changes = false
  }
  const fixed =
    (go: typeof push): typeof push =>
    (to, state) => {
      const place = inside(typeof to === 'string' ? parsePath(to) : to)
      if (!isNarrow() || !isSection(place.pathname)) return go(to, state)
      const { key, pathname } = history.location
      const from = barOf(key, inside({ pathname }).pathname)
      const section = barOf('', place.pathname)
      // On its way to one, what is open was kept already.
      if (!next) changes = from !== section
      if (!next && changes) leave(key)
      const was = (state as Partial<Resume> | null)?.resume && from !== section ? leftIn(section) : undefined
      const all = was?.map((address) => (basename === '/' ? '' : basename) + address) ?? [to]
      // The router counts here the entries under this one, also when the page is loaded again.
      const under = (window.history.state as { idx?: number } | null)?.idx ?? 0
      if (!under) return put(all)
      const leaving = !!next
      next = all
      if (!leaving) history.go(-under)
    }
  history.push = fixed(push)
  history.replace = fixed(replace)
  /** At the bottom, puts there the section that was asked for. */
  const settle = () => {
    const all = next
    next = undefined
    if (all) put(all)
    return !!all
  }
  return { history, settle, isQuiet: () => quiet, isChange: () => changes }
}

/** BrowserRouter, which draws the new page at once and gives no place to move from one to the other. */
export function MovingRouter({ basename, children }: { basename: string; children: ReactNode }) {
  const [inside] = useState(() => ({ pathname = '/', search = '' }: { pathname?: string; search?: string }): Place => ({
    pathname: (basename !== '/' && pathname.startsWith(basename) ? pathname.slice(basename.length) : pathname) || '/',
    search,
  }))
  const [{ history, settle, isQuiet, isChange }] = useState(() => createHistory(basename, inside))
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
      if ((action === 'POP' && settle()) || isQuiet()) return
      const before = shown
      shown = now
      const show = () => setNow({ action, location })
      // Another section is there at once, as it was. Its own list is under what was open.
      if (isChange()) show()
      else move(before, now, action === 'POP', show)
    })
  }, [history, settle, isQuiet, isChange, inside])

  return (
    <Router basename={basename} location={now.location} navigationType={now.action} navigator={history}>
      {children}
    </Router>
  )
}
