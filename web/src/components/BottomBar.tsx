import { CircleUser, Inbox, MessagesSquare, UsersRound, type LucideIcon } from 'lucide-react'
import { NavLink, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'
import { useWaitingCount } from '@/lib/waiting'

/** On a phone: the conversations, the people, what waits and the caller's own. */
export function BottomBar() {
  const { can } = useAuth()
  const waiting = useWaitingCount()
  const reads = can(Permission.RoomRead)
  return (
    <nav aria-label="Sections" className="flex shrink-0 border-t bg-sidebar pb-(--below)">
      {reads && <Item to="/chats" icon={MessagesSquare} label="Chats" holds="/threads" />}
      {reads && <Item to="/team" icon={UsersRound} label="People" />}
      {reads && <Item to="/waiting" icon={Inbox} label="Waiting" count={waiting} />}
      <Item to="/me" icon={CircleUser} label="You" />
    </nav>
  )
}

interface ItemProps {
  to: string
  icon: LucideIcon
  label: string
  count?: number
  /** Another page that is reached from it. */
  holds?: string
}

function Item({ to, icon: Icon, label, count = 0, holds }: ItemProps) {
  const within = useLocation().pathname === holds
  return (
    <NavLink
      to={to}
      className={({ isActive }) =>
        cn(
          'relative flex h-14 flex-1 flex-col items-center justify-center gap-0.5 text-[11px] font-medium text-faint select-none [-webkit-touch-callout:none] active:opacity-60',
          (isActive || within) && 'text-foreground',
        )
      }
    >
      <Icon className="size-5" aria-hidden />
      {label}
      {count > 0 && (
        <span className="absolute top-1.5 left-[calc(50%+6px)] grid h-4 min-w-4 place-items-center rounded-full bg-primary px-1 text-[10px] font-semibold text-primary-foreground tabular-nums">
          {count > 99 ? '99+' : count}
        </span>
      )}
    </NavLink>
  )
}
