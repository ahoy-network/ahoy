import { MoreHorizontal, type LucideIcon } from 'lucide-react'
import { Fragment, useEffect, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Popover } from '@/components/ui/popover'
import { cn } from '@/lib/utils'

export interface MenuItem {
  label: string
  icon?: LucideIcon
  /** It takes something away. */
  danger?: boolean
  /** A line sets it apart from the ones before. */
  apart?: boolean
  onSelect: () => void
}

/** What else can be done with something, behind three dots or another `icon`. With nothing to do there is no button. */
export function Menu({
  label,
  items,
  disabled,
  icon: Icon = MoreHorizontal,
  className,
}: {
  label: string
  items: MenuItem[]
  disabled?: boolean
  icon?: LucideIcon
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  if (items.length === 0) return null
  return (
    <>
      <Button
        ref={button}
        variant="ghost"
        size="icon"
        className={className}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={label}
        disabled={disabled}
        onClick={() => setOpen(!open)}
      >
        <Icon aria-hidden />
      </Button>
      {open && (
        <Popover anchor={button} align="end" className="min-w-44!" onClose={() => setOpen(false)}>
          <Items
            label={label}
            items={items}
            onSelect={(item) => {
              setOpen(false)
              button.current?.focus()
              item.onSelect()
            }}
          />
        </Popover>
      )}
    </>
  )
}

function Items({ label, items, onSelect }: { label: string; items: MenuItem[]; onSelect: (item: MenuItem) => void }) {
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => list.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus(), [])
  return (
    <div
      ref={list}
      role="menu"
      aria-label={label}
      onKeyDown={(e) => {
        if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
        e.preventDefault()
        const all = [...e.currentTarget.querySelectorAll<HTMLElement>('[role=menuitem]')]
        const at = all.indexOf(document.activeElement as HTMLElement)
        all[(at + (e.key === 'ArrowDown' ? 1 : -1) + all.length) % all.length]?.focus()
      }}
    >
      {items.map((item) => (
        <Fragment key={item.label}>
          {item.apart && <hr className="my-1" />}
          <button
            type="button"
            role="menuitem"
            className={cn(
              'flex h-8 w-full items-center gap-2.5 rounded-md px-2 text-left hover:bg-hover focus-visible:bg-hover focus-visible:outline-none finger:h-11',
              item.danger && 'text-destructive',
            )}
            onClick={() => onSelect(item)}
          >
            {item.icon && <item.icon className={cn('size-4 shrink-0', !item.danger && 'text-muted-foreground')} aria-hidden />}
            {item.label}
          </button>
        </Fragment>
      ))}
    </div>
  )
}
