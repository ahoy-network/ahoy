import { X } from 'lucide-react'
import { useRef, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'

/** What a phone shows at its bottom edge, where the thumb is, over the page. */
export function Sheet({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const pressed = useRef(false)
  return (
    <dialog
      ref={(el) => {
        if (!el || el.open) return
        el.showModal()
        // Otherwise the browser marks the first button, as if it were chosen.
        el.focus()
      }}
      tabIndex={-1}
      aria-label={title}
      className="mx-auto mt-auto mb-0 max-h-[80dvh] w-full max-w-[520px] animate-rise flex-col overflow-hidden rounded-t-2xl bg-card pb-[calc(var(--below)+8px)] text-foreground shadow-overlay outline-none backdrop:bg-black/40 open:flex"
      onClose={onClose}
      onPointerDownCapture={() => (pressed.current = true)}
      onClickCapture={(e) => {
        // The finger that opened it by holding something lifts over it, and has chosen nothing. A key has no detail.
        if (!pressed.current && e.detail > 0) e.stopPropagation()
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <header className="flex shrink-0 items-center justify-between pt-2 pr-2 pl-5">
        <h2 className="min-w-0 truncate font-semibold">{title}</h2>
        <Button variant="ghost" size="icon" aria-label="Close" onClick={onClose}>
          <X aria-hidden />
        </Button>
      </header>
      <div className="min-h-0 overflow-y-auto overscroll-contain">{children}</div>
    </dialog>
  )
}
