import type { ComponentProps } from 'react'
import { Link, useLocation, useNavigate, useResolvedPath } from 'react-router-dom'

import { cameFrom } from '@/lib/motion'

/** Leaves a screen. When one came from there it goes back, so that the phone's own way back does not open it again. */
export function BackLink({ to, onClick, ...props }: Omit<ComponentProps<typeof Link>, 'to'> & { to: string }) {
  const { key } = useLocation()
  const { pathname, search } = useResolvedPath(to)
  const navigate = useNavigate()
  return (
    <Link
      {...props}
      to={to}
      onClick={(e) => {
        onClick?.(e)
        if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
        // `?` alone is a search without anything in it.
        if (cameFrom(key) !== pathname + (search === '?' ? '' : search)) return
        e.preventDefault()
        void navigate(-1)
      }}
    />
  )
}
