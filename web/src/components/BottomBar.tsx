import { Bell, MessagesSquare, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { useActivityCount } from '@/lib/activity'
import { isSection } from '@/lib/motion'
import { useMyName } from '@/lib/people'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'

const icon = (Icon: LucideIcon) => <Icon className="size-6" strokeWidth={1.9} aria-hidden />

/** On a phone: the conversations, what is for the caller and the caller's own. It floats over the page. */
export function BottomBar() {
  const { me, can } = useAuth()
  const { pathname } = useLocation()
  const count = useActivityCount()
  const name = useMyName()
  const you = { to: '/me', label: 'You', mark: <Avatar user={me?.user.id ?? ''} name={name} size={20} /> }
  const items: Omit<ItemProps, 'on'>[] = can(Permission.RoomRead)
    ? [
        { to: '/chats', label: 'Chats', mark: icon(MessagesSquare) },
        { to: '/activity', label: 'Activity', mark: icon(Bell), count },
        you,
      ]
    : [you]
  // The other views of the caller's own are among its tabs, and the rest is opened from the chats.
  const open = items.some((i) => i.to === pathname) ? pathname : isSection(pathname) ? '/me' : '/chats'
  const at = items.findIndex((i) => i.to === open)
  return (
    <div
      className={cn(
        'pointer-events-none absolute inset-x-0 bottom-0 z-20 flex h-(--bar) items-end justify-center bg-linear-to-t to-transparent px-5 pb-(--bar-from) in-data-keyboard:hidden',
        pathname === '/chats' ? 'from-sidebar' : 'from-background',
      )}
    >
      <nav aria-label="Sections" className="glass pointer-events-auto h-(--bar-tall) w-full max-w-[340px] rounded-full p-1">
        <div className="relative flex h-full">
          {at >= 0 && (
            <span
              aria-hidden
              className="absolute inset-y-0 left-0 rounded-full bg-selected transition-transform duration-300 ease-[cubic-bezier(0.2,0.8,0.2,1)]"
              style={{ width: `${100 / items.length}%`, transform: `translateX(${at * 100}%)` }}
            />
          )}
          {items.map((i, n) => (
            <Item key={i.to} {...i} on={n === at} />
          ))}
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
}

function Item({ to, label, mark, count = 0, on }: ItemProps) {
  return (
    <Link
      to={to}
      aria-current={on ? 'page' : undefined}
      className={cn(
        'relative flex flex-1 flex-col items-center justify-center gap-0.5 rounded-full text-[11px] leading-tight font-medium text-muted-foreground transition-transform select-none [-webkit-touch-callout:none] active:scale-95 short:flex-row short:gap-2',
        on && 'font-semibold text-foreground',
      )}
    >
      <span className="relative">
        {mark}
        {count > 0 && (
          <span className="absolute -top-1 left-3.5 grid h-[18px] min-w-[18px] place-items-center rounded-full bg-primary px-1 text-[10px] font-semibold text-primary-foreground tabular-nums">
            {count > 99 ? '99+' : count}
          </span>
        )}
      </span>
      {label}
    </Link>
  )
}
