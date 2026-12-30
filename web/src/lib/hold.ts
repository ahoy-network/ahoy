import { useEffect, useRef, useSyncExternalStore, type MouseEvent, type PointerEvent } from 'react'

const HOLD = 450 // milliseconds, before the phone does something of its own
const STILL = 10 // pixels a finger moves without meaning to

/** A part of the element where a finger does what it always does, such as a text one writes. */
const apart = (e: MouseEvent) => e.target instanceof Element && !!e.target.closest('[data-no-hold]')

/** What an element needs to hear that a finger stays on it. Whoever uses it keeps the phone from selecting its text. */
export function useHold(onHold: () => void) {
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const from = useRef({ x: 0, y: 0 })
  const held = useRef(false)
  const stop = () => clearTimeout(timer.current)
  useEffect(() => () => clearTimeout(timer.current), [])
  return {
    onPointerDown: (e: PointerEvent) => {
      stop()
      held.current = false
      // Two fingers are for zooming.
      if (!e.isPrimary || apart(e)) return
      from.current = { x: e.clientX, y: e.clientY }
      timer.current = setTimeout(() => {
        held.current = true
        onHold()
      }, HOLD)
    },
    onPointerMove: (e: PointerEvent) => {
      if (Math.hypot(e.clientX - from.current.x, e.clientY - from.current.y) > STILL) stop()
    },
    onPointerUp: stop,
    onPointerCancel: stop,
    onContextMenu: (e: MouseEvent) => {
      if (!apart(e)) e.preventDefault()
    },
    // The finger that held a link does not follow it.
    onClickCapture: (e: MouseEvent) => {
      if (!held.current) return
      held.current = false
      e.preventDefault()
      e.stopPropagation()
    },
  }
}

const KEY = 'ahoy.hold'
const listeners = new Set<() => void>()

/** The person knows that a message is held, and is not told again on this device. */
export function learnHold(): void {
  if (localStorage.getItem(KEY)) return
  localStorage.setItem(KEY, 'known')
  listeners.forEach((l) => l())
}

export const useKnowsHold = () =>
  useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => localStorage.getItem(KEY) !== null,
  )
