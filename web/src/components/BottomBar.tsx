import { Bell, House, MessagesSquare, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { useActivityCount } from '@/lib/activity'
import { barOf, RESUME } from '@/lib/motion'
import { Permission } from '@/lib/permissions'
import type { Side } from '@/lib/strip'
import { useTalksUnread } from '@/lib/talks'
import { cn } from '@/lib/utils'

const icon = (Icon: LucideIcon) => <Icon className="size-6" strokeWidth={1.9} aria-hidden />

// In the middle of the clock, which is not that of the strip.
export function InStrip({ side, className, children }: { side: Side; className: string; children: ReactNode }) {
  return (
    <div
      className={cn(
        'absolute z-40 w-12 in-data-keyboard:hidden',
        side === 'right' ? 'right-[calc(env(safe-area-inset-right)*0.571-24px)]' : 'left-[calc(env(safe-area-inset-left)*0.571-24px)]',
        className,
      )}
    >
      {children}
    </div>
  )
}

interface Props {
  side?: Side
  /** The section whose list is beside the page, and how to change it. Without it, each section is a page. */
  list?: { open: string; onOpen: (section: string) => void }
}

/**
 * With a finger: everything the caller has, their direct messages and what is for them. It floats over the page, or over
 * the `list` beside it, or, with `side`, under the clock in the strip.
 */
export function BottomBar({ side, list }: Props) {
  const { can } = useAuth()
  const { key, pathname } = useLocation()
  const count = useActivityCount()
  const unread = useTalksUnread()
  if (!can(Permission.RoomRead)) return null
  const items = [
    { to: '/chats', label: 'Home', mark: icon(House) },
    { to: '/messages', label: 'Messages', mark: icon(MessagesSquare), count: unread },
    { to: '/activity', label: 'Activity', mark: icon(Bell), count },
  ]
  const open = list?.open ?? barOf(key, pathname)
  const at = items.findIndex((i) => i.to === open)
  const each = items.map((i, n) => <Item key={i.to} {...i} on={n === at} bare={!!side} onOpen={list && (() => list.onOpen(i.to))} />)
  if (side) {
    return (
      <InStrip side={side} className="bottom-[max(24px,var(--below))]">
        <nav aria-label="Sections" className="glass rounded-full p-1 [view-transition-name:sections]">
          <div className="relative flex flex-col">
            <span
              aria-hidden
              className="absolute inset-x-0 top-0 h-[52px] rounded-full bg-selected transition-transform duration-300 ease-[cubic-bezier(0.2,0.8,0.2,1)]"
              style={{ transform: `translateY(${at * 100}%)` }}
            />
            {each}
          </div>
        </nav>
      </InStrip>
    )
  }
  return (
    <div
      data-bar
      className={cn(
        'pointer-events-none absolute inset-x-0 bottom-0 z-20 flex h-(--bar) items-end justify-center bg-linear-to-t to-transparent px-5 pb-(--bar-from) in-data-keyboard:hidden',
        list || pathname === '/chats' ? 'from-sidebar' : 'from-background',
      )}
    >
      <nav aria-label="Sections" className="glass pointer-events-auto h-(--bar-tall) w-full max-w-[340px] rounded-full p-1">
        <div className="relative flex h-full">
          <span
            aria-hidden
            className="absolute inset-y-0 left-0 rounded-full bg-selected transition-transform duration-300 ease-[cubic-bezier(0.2,0.8,0.2,1)]"
            style={{ width: `${100 / items.length}%`, transform: `translateX(${at * 100}%)` }}
          />
          {each}
        </div>
      </nav>
    </div>
  )
}

interface ItemProps {
  to: string
  label: string
  mark: ReactNode
  count?: number
  on: boolean
  /** Without its name in sight. */
  bare: boolean
  onOpen?: () => void
}

function Item({ to, label, mark, count = 0, on, bare, onOpen }: ItemProps) {
  const className = cn(
    'relative flex flex-1 flex-col items-center justify-center gap-0.5 rounded-full text-[11px] leading-tight font-medium text-muted-foreground transition-transform select-none [-webkit-touch-callout:none] active:scale-95 short:flex-row short:gap-2',
    bare && 'h-[52px] flex-none',
    on && 'font-semibold text-foreground',
  )
  const inside = (
    <>
      <span className="relative">
        {mark}
        {count > 0 && (
          <span className="absolute -top-1 left-3.5 grid h-[18px] min-w-[18px] place-items-center rounded-full bg-primary px-1 text-[10px] font-semibold text-primary-foreground tabular-nums">
            {count > 99 ? '99+' : count}
          </span>
        )}
      </span>
      <span className={cn(bare && 'sr-only')}>{label}</span>
    </>
  )
  if (onOpen) {
    return (
      <button type="button" aria-pressed={on} className={className} onClick={onOpen}>
        {inside}
      </button>
    )
  }
  return (
    // As it was left; pressed again, its list.
    <Link to={to} state={on ? undefined : RESUME} aria-current={on ? 'page' : undefined} className={className}>
      {inside}
    </Link>
  )
}
