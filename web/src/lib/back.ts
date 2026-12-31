import { useEffect, type MouseEvent } from 'react'
import { useLocation, useNavigate, useResolvedPath } from 'react-router-dom'

import { above, cameFrom, isLast, stepsTo } from '@/lib/motion'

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

const SIDE = 30 // pixels from the side where the finger begins
const MEANT = 8 // pixels before it says which way it goes
const FAR = 90 // pixels that go back by themselves
const FAST = 0.4 // pixels per millisecond that go back however short

/**
 * The finger from the side, where the phone has nothing to go back to. The list cannot be put under the page
 * beforehand: Safari leaves out what a page adds to the history before anyone has touched it.
 */
export function useEdge(on: boolean): void {
  const { key, pathname, search } = useLocation()
  const navigate = useNavigate()
  useEffect(() => {
    const to = above({ pathname, search })
    if (!on || !to || !isLast(key)) return
    let start: { x: number; y: number; at: number } | undefined
    const onStart = (e: TouchEvent) => {
      const [t] = e.touches
      const over = e.target instanceof Element && e.target.closest('dialog')
      start = t && e.touches.length === 1 && t.clientX < SIDE && !over ? { x: t.clientX, y: t.clientY, at: e.timeStamp } : undefined
    }
    const onMove = (e: TouchEvent) => {
      const [t] = e.touches
      if (!start || !t) return
      const x = t.clientX - start.x
      const y = Math.abs(t.clientY - start.y)
      if (Math.hypot(x, y) >= MEANT && x < y * 1.5) start = undefined
    }
    const onEnd = (e: TouchEvent) => {
      const [t] = e.changedTouches
      if (start && t) {
        const x = t.clientX - start.x
        if (x > FAR || (x > MEANT * 3 && x / Math.max(1, e.timeStamp - start.at) > FAST)) void navigate(to, { replace: true })
      }
      start = undefined
    }
    // The phone took it for a gesture of its own.
    const onCancel = () => (start = undefined)
    const passive = { passive: true }
    window.addEventListener('touchstart', onStart, passive)
    window.addEventListener('touchmove', onMove, passive)
    window.addEventListener('touchend', onEnd, passive)
    window.addEventListener('touchcancel', onCancel, passive)
    return () => {
      window.removeEventListener('touchstart', onStart)
      window.removeEventListener('touchmove', onMove)
      window.removeEventListener('touchend', onEnd)
      window.removeEventListener('touchcancel', onCancel)
    }
  }, [on, key, pathname, search, navigate])
}
