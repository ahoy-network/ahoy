import type { MouseEvent } from 'react'
import { useLocation, useNavigate, useResolvedPath } from 'react-router-dom'

import { cameFrom, stepsTo } from '@/lib/motion'

/**
 * For a link to a place that may be open under this one: then it goes back to it, instead of opening it again over
 * this. With `far` it may be under others, which are left too.
 */
export function useGoBack(to: string, { far = false } = {}): (e: MouseEvent) => void {
  const { key } = useLocation()
  const { pathname, search } = useResolvedPath(to)
  const navigate = useNavigate()
  return (e) => {
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    // `?` alone is a search without anything in it.
    const address = pathname + (search === '?' ? '' : search)
    const steps = far ? stepsTo(key, address) : cameFrom(key) === address ? 1 : undefined
    if (!steps) return
    e.preventDefault()
    void navigate(-steps)
  }
}
