import { useEffect, useRef, type RefObject } from 'react'

/**
 * Keeps in sight what one was reading when a list of messages gets another width, as in a phone that unfolds: the
 * lines break elsewhere, and the browser only keeps the distance to the end. Returns what to call on each scroll, with
 * whether the end is in view, which the list keeps by itself.
 */
export function usePlace(box: RefObject<HTMLElement | null>): (end: boolean) => void {
  const place = useRef<{ row: Element; top: number }>(undefined)

  useEffect(() => {
    const el = box.current
    if (!el || typeof ResizeObserver === 'undefined') return
    let width = el.clientWidth
    const seen = new ResizeObserver(() => {
      const now = el.clientWidth
      // Out of sight it has none, and what is said meanwhile does not count.
      if (!now || now === width) return
      width = now
      const at = place.current
      if (at?.row.isConnected) el.scrollTop += topIn(el, at.row) - at.top
    })
    seen.observe(el)
    return () => seen.disconnect()
  }, [box])

  return (end) => {
    const el = box.current
    if (!el?.clientWidth) return
    const row = end ? undefined : firstSeen(el)
    place.current = row && { row, top: topIn(el, row) }
  }
}

const topIn = (el: Element, row: Element) => row.getBoundingClientRect().top - el.getBoundingClientRect().top

/** The first message in sight. They are in order, so half of them are left out each time. */
function firstSeen(el: Element): Element | undefined {
  const rows = el.querySelectorAll('ol > li')
  let from = 0
  let to = rows.length
  while (from < to) {
    const half = (from + to) >> 1
    if (topIn(el, rows[half]!) + rows[half]!.clientHeight > 0) to = half
    else from = half + 1
  }
  return rows[from]
}
