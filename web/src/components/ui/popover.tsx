import { useEffect, useEffectEvent, useLayoutEffect, useRef, type ReactNode, type RefObject } from 'react'

import { cn } from '@/lib/utils'

const GAP = 4
const EDGE = 8
const TALLEST = 340

/**
 * What a control opens next to it. It is over everything, dialogs included, and
 * no box around the control cuts it. Whoever opens it puts the focus inside.
 */
export function Popover({
  anchor,
  align,
  className,
  onClose,
  children,
}: {
  anchor: RefObject<HTMLElement | null>
  /** The side of the control it lines up with; without it, the one that leaves it towards the middle of the page. */
  align?: 'start' | 'end'
  className?: string
  onClose: () => void
  children: ReactNode
}) {
  const box = useRef<HTMLDivElement>(null)
  const close = useEffectEvent(onClose)

  useLayoutEffect(() => {
    const el = box.current
    const by = anchor.current
    if (!el || !by) return
    el.showPopover()
    const place = () => {
      const at = by.getBoundingClientRect()
      const below = window.innerHeight - at.bottom - GAP - EDGE
      const above = at.top - GAP - EDGE
      el.style.minWidth = `${Math.min(at.width, window.innerWidth - 2 * EDGE)}px`
      el.style.maxWidth = `${Math.min(Math.max(at.width, 340), window.innerWidth - 2 * EDGE)}px`
      el.style.maxHeight = `${TALLEST}px`
      const up = el.offsetHeight > below && above > below
      el.style.maxHeight = `${Math.min(TALLEST, up ? above : below)}px`
      // Held by the side of the control, so it stays there when it gets shorter.
      el.style.top = up ? 'auto' : `${at.bottom + GAP}px`
      el.style.bottom = up ? `${window.innerHeight - at.top + GAP}px` : 'auto'
      const side = align ?? (at.left + at.width / 2 > window.innerWidth / 2 ? 'end' : 'start')
      const left = side === 'end' ? at.right - el.offsetWidth : at.left
      el.style.left = `${Math.max(EDGE, Math.min(left, window.innerWidth - el.offsetWidth - EDGE))}px`
    }
    const scrolled = (e: Event) => {
      if (!el.contains(e.target as Node)) place()
    }
    place()
    window.addEventListener('resize', place)
    window.addEventListener('scroll', scrolled, true)
    return () => {
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', scrolled, true)
    }
  }, [anchor, align])

  useEffect(() => {
    const outside = (e: PointerEvent) => {
      const on = e.target as Node
      if (!box.current?.contains(on) && !anchor.current?.contains(on)) close()
    }
    window.addEventListener('pointerdown', outside, true)
    return () => window.removeEventListener('pointerdown', outside, true)
  }, [anchor])

  return (
    <div
      ref={box}
      popover="manual"
      className={cn(
        'fixed right-auto flex flex-col overflow-hidden rounded-lg bg-popover p-1 text-left text-[13px] font-normal text-popover-foreground shadow-overlay max-md:text-[15px]',
        className,
      )}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return
        // Only this closes, not the dialog it is in.
        e.preventDefault()
        e.stopPropagation()
        onClose()
        anchor.current?.focus()
      }}
      onBlur={(e) => {
        const to = e.relatedTarget
        if (to && !e.currentTarget.contains(to) && !anchor.current?.contains(to)) onClose()
      }}
    >
      {children}
    </div>
  )
}
