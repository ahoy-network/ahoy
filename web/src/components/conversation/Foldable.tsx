import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'

import { cn } from '@/lib/utils'

const FOLDED = 320 // pixels of a long message that are shown
const WORTH = 120 // pixels that have to be left out for it to be worth folding

/** Shows the beginning of what is long, and the rest when one asks. `whole` is how it starts. */
export function Foldable({ whole, children }: { whole?: boolean; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null)
  const inside = useRef<HTMLDivElement>(null)
  const [long, setLong] = useState(false)
  const [open, setOpen] = useState(!!whole)
  const folded = long && !open

  useLayoutEffect(() => {
    const el = inside.current
    if (!el) return
    const measure = () => setLong(el.offsetHeight > FOLDED + WORTH)
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const seen = new ResizeObserver(measure)
    seen.observe(el)
    return () => seen.disconnect()
  }, [])

  // The list keeps its distance to the end, so what one is reading would go up.
  const toggle = () => {
    const el = box.current
    const top = el?.getBoundingClientRect().top ?? 0
    flushSync(() => setOpen(!open))
    const list = el?.closest('[data-messages]')
    if (el && list) list.scrollTop += el.getBoundingClientRect().top - top
  }

  return (
    <div ref={box}>
      <div
        className={cn(folded && 'overflow-clip [mask-image:linear-gradient(to_bottom,black_calc(100%-56px),transparent)]')}
        style={folded ? { maxHeight: FOLDED } : undefined}
      >
        <div ref={inside}>{children}</div>
      </div>
      {long && (
        <button
          type="button"
          aria-expanded={open}
          className="flex items-center text-[13px] font-medium text-link underline-offset-4 hover:underline finger:min-h-11"
          onClick={toggle}
        >
          {open ? 'Show less' : 'Show more'}
        </button>
      )}
    </div>
  )
}
