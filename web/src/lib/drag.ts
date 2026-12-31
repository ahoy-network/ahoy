import { useCallback, useEffect, useMemo, useRef, type PointerEvent } from 'react'

import { isStill } from '@/lib/motion'

const MEANT = 8 // pixels before a finger says which way it goes
const FAR = 110 // pixels that close by themselves
const FAST = 0.5 // pixels per millisecond that close however short
const EASE = 'cubic-bezier(0.2, 0.8, 0.2, 1)'

/** Whether something between the finger and the dialog still has to go up before the dialog comes down. */
function scrolled(from: EventTarget | null, to: Element): boolean {
  for (let el = from instanceof Element ? from : null; el && el !== to; el = el.parentElement) if (el.scrollTop > 0) return true
  return false
}

/** How little of what is behind stays dark. */
const pulledBy = (y: number) => Math.min(1, y / 400)

function slide(el: HTMLElement, frames: Keyframe[], ms: number): Promise<unknown> {
  if (!el.animate || isStill()) return Promise.resolve()
  return el.animate(frames, { duration: ms, easing: EASE, fill: 'forwards' }).finished.catch(() => {})
}

/**
 * A dialog over the page that a finger pulls down to close. Give `dialog` as its ref, which also opens it, and close it
 * with `close`, so that it goes the way it came.
 */
export function usePulled(onClose: () => void) {
  const latest = useRef(onClose)
  useEffect(() => {
    latest.current = onClose
  }, [onClose])
  const open = useRef<HTMLDialogElement>(null)
  const leaving = useRef(false)

  const close = useCallback((from = 0) => {
    const el = open.current
    if (!el || leaving.current) return
    leaving.current = true
    void slide(el, [{ transform: `translateY(${from}px)`, '--pulled': pulledBy(from) }, { transform: 'translateY(100%)', '--pulled': 1 }], 180).then(() => latest.current())
  }, [])

  const dialog = useCallback(
    (el: HTMLDialogElement) => {
      open.current = el
      leaving.current = false
      if (!el.open) {
        el.showModal()
        // Otherwise the browser marks the first button, as if it were chosen.
        el.focus()
      }

      let start: { x: number; y: number; at: number } | undefined
      let pulling = false
      const pull = (y: number) => {
        el.style.transform = y ? `translateY(${y}px)` : ''
        el.style.setProperty('--pulled', String(pulledBy(y)))
      }
      const onStart = (e: TouchEvent) => {
        const [t] = e.touches
        const zoomed = (window.visualViewport?.scale ?? 1) > 1.01
        start = t && e.touches.length === 1 && !zoomed && !leaving.current ? { x: t.clientX, y: t.clientY, at: e.timeStamp } : undefined
        if (!start && pulling) {
          pulling = false
          pull(0)
        }
      }
      const onMove = (e: TouchEvent) => {
        const [t] = e.touches
        if (!start || !t) return
        const x = t.clientX - start.x
        const y = t.clientY - start.y
        if (!pulling) {
          if (Math.hypot(x, y) < MEANT) return
          if (y < Math.abs(x) * 1.2 || scrolled(e.target, el) || !e.cancelable) {
            start = undefined
            return
          }
          pulling = true
        }
        e.preventDefault()
        pull(Math.max(0, y))
      }
      const onEnd = (e: TouchEvent) => {
        if (!pulling || !start) return
        const y = Math.max(0, (e.changedTouches[0]?.clientY ?? start.y) - start.y)
        const speed = y / Math.max(1, e.timeStamp - start.at)
        pulling = false
        start = undefined
        if (e.type === 'touchend' && (y > FAR || (speed > FAST && y > MEANT * 3))) return close(y)
        pull(0)
        if (!isStill()) el.animate?.([{ transform: `translateY(${y}px)` }, { transform: 'none' }], { duration: 200, easing: EASE })
      }
      el.addEventListener('touchstart', onStart, { passive: true })
      el.addEventListener('touchmove', onMove, { passive: false })
      el.addEventListener('touchend', onEnd)
      el.addEventListener('touchcancel', onEnd)
      return () => {
        el.removeEventListener('touchstart', onStart)
        el.removeEventListener('touchmove', onMove)
        el.removeEventListener('touchend', onEnd)
        el.removeEventListener('touchcancel', onEnd)
      }
    },
    [close],
  )
  return { dialog, close }
}

const CLICK = 400 // milliseconds after a finger lifts, when a click is still its own
export const REPLIES = 56 // pixels that a message is pulled to answer it

/** Whether the finger is on something that moves sideways by itself, or on what is written. */
function sideways(from: EventTarget | null, to: Element): boolean {
  if (from instanceof Element && from.closest('[data-no-hold]')) return true
  for (let el = from instanceof Element ? from : null; el && el !== to; el = el.parentElement)
    if (el.scrollWidth > el.clientWidth + 1 && /auto|scroll/.test(getComputedStyle(el).overflowX)) return true
  return false
}

/**
 * What an element needs so that a finger pulls it to the left, and lets go, to answer. It has to leave sideways
 * movements to us (`touch-pan-y`), and its parent knows from `--pull` how far it is, from 0 to 1.
 */
export function useSwipe(onSwipe: (() => void) | undefined) {
  const latest = useRef(onSwipe)
  useEffect(() => {
    latest.current = onSwipe
  }, [onSwipe])
  const start = useRef<{ x: number; y: number }>(undefined)
  const far = useRef(0)
  const moved = useRef(false)
  const letGo = useRef(0)

  return useMemo(() => {
    const show = (el: HTMLElement, x: number) => {
      far.current = x
      el.style.transform = x ? `translateX(${-x}px)` : ''
      el.parentElement?.style.setProperty('--pull', String(Math.min(1, x / REPLIES)))
    }
    const release = (e: PointerEvent<HTMLElement>) => {
      const x = far.current
      start.current = undefined
      if (moved.current) letGo.current = e.timeStamp
      if (!x) return
      show(e.currentTarget, 0)
      if (!isStill()) e.currentTarget.animate?.([{ transform: `translateX(${-x}px)` }, { transform: 'none' }], { duration: 180, easing: EASE })
      if (e.type === 'pointerup' && x >= REPLIES) latest.current?.()
    }
    return {
      onPointerDown: (e: PointerEvent<HTMLElement>) => {
        moved.current = false
        const may = latest.current && e.isPrimary && e.pointerType === 'touch' && !sideways(e.target, e.currentTarget)
        start.current = may ? { x: e.clientX, y: e.clientY } : undefined
      },
      onPointerMove: (e: PointerEvent<HTMLElement>) => {
        if (!start.current) return
        const x = start.current.x - e.clientX
        const y = Math.abs(e.clientY - start.current.y)
        if (!moved.current) {
          if (Math.hypot(x, y) < MEANT) return
          if (x < y * 1.5) {
            start.current = undefined
            return
          }
          moved.current = true
          e.currentTarget.setPointerCapture?.(e.pointerId)
        }
        const before = far.current
        // Past the point it goes on, but harder.
        const now = Math.max(0, x <= REPLIES ? x : REPLIES + (x - REPLIES) / 4)
        if (before < REPLIES && now >= REPLIES) navigator.vibrate?.(8)
        show(e.currentTarget, now)
      },
      onPointerUp: release,
      onPointerCancel: release,
      /** The finger turned out to mean something else. */
      cancel: () => (start.current = undefined),
      /** Whether that finger pulled, so what it lifts over was not touched. */
      pulled: (click: { timeStamp: number }) => moved.current && click.timeStamp - letGo.current < CLICK,
    }
  }, [])
}
