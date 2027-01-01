import { X } from 'lucide-react'
import type { ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

/** Asks for something over the page, until it is answered or closed. */
export function Dialog({
  title,
  above,
  actions,
  wide,
  onClose,
  children,
}: {
  title: string
  /** What stays in sight while the rest scrolls. */
  above?: ReactNode
  actions?: ReactNode
  /** For what is read in long lines. */
  wide?: boolean
  onClose: () => void
  children: ReactNode
}) {
  return (
    <dialog
      ref={(el) => {
        if (el && !el.open) el.showModal()
      }}
      aria-label={title}
      className={cn(
        'm-auto flex-col overflow-hidden rounded-lg bg-card text-foreground shadow-overlay backdrop:bg-black/40 open:flex',
        wide ? 'w-[min(820px,94vw)]' : 'w-[min(520px,94vw)]',
      )}
      onClose={onClose}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <header className="flex h-12 shrink-0 items-center justify-between border-b pr-2.5 pl-5">
        <h2 className="min-w-0 truncate font-semibold">{title}</h2>
        <Button variant="ghost" size="icon" aria-label="Close" onClick={onClose}>
          <X aria-hidden />
        </Button>
      </header>
      {above && <div className="shrink-0 border-b px-5 py-3">{above}</div>}
      <div className="min-h-0 space-y-4 overflow-y-auto px-5 py-4">{children}</div>
      {actions && <footer className="flex justify-end gap-2 border-t px-5 py-3">{actions}</footer>}
    </dialog>
  )
}
