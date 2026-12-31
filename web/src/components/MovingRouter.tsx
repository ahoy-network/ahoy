import { useLayoutEffect, useState, type ReactNode } from 'react'
import { Router, UNSAFE_createBrowserHistory as createBrowserHistory } from 'react-router-dom'

import { begin, follow, move, watchPhone } from '@/lib/motion'

/** BrowserRouter, which draws the new page at once and gives no place to move from one to the other. */
export function MovingRouter({ basename, children }: { basename: string; children: ReactNode }) {
  const [history] = useState(() => createBrowserHistory({ window, v5Compat: true }))
  const [now, setNow] = useState({ action: history.action, location: history.location })

  useLayoutEffect(() => watchPhone(), [])
  useLayoutEffect(() => {
    let last = history.location
    const inside = ({ pathname, search }: typeof last) => ({
      pathname: (basename !== '/' && pathname.startsWith(basename) ? pathname.slice(basename.length) : pathname) || '/',
      search,
    })
    begin(last.key, inside(last))
    return history.listen(({ action, location }) => {
      const before = inside(last)
      const now = inside(location)
      follow(action, last.key, location.key, now)
      last = location
      move(before, now, action === 'POP', () => setNow({ action, location }))
    })
  }, [history, basename])

  return (
    <Router basename={basename} location={now.location} navigationType={now.action} navigator={history}>
      {children}
    </Router>
  )
}
