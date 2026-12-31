import { Bell, CircleUser, MessagesSquare, UsersRound, type LucideIcon } from 'lucide-react'
import { NavLink } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { useActivityCount } from '@/lib/activity'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'

/** On a phone: the conversations, what is for the caller, the people and the caller's own. */
export function BottomBar() {
  const { can } = useAuth()
  const count = useActivityCount()
  const reads = can(Permission.RoomRead)
  return (
    <nav aria-label="Sections" className="flex shrink-0 border-t bg-sidebar pb-(--below)">
      {reads && <Item to="/chats" icon={MessagesSquare} label="Chats" />}
      {reads && <Item to="/activity" icon={Bell} label="Activity" count={count} />}
      {reads && <Item to="/team" icon={UsersRound} label="People" />}
      <Item to="/me" icon={CircleUser} label="You" />
    </nav>
  )
}

interface ItemProps {
  to: string
  icon: LucideIcon
  label: string
  count?: number
}

function Item({ to, icon: Icon, label, count = 0 }: ItemProps) {
  return (
    <NavLink
      to={to}
      className={({ isActive }) =>
        cn(
          'relative flex h-14 flex-1 flex-col items-center justify-center gap-0.5 text-[11px] font-medium text-faint select-none [-webkit-touch-callout:none] active:opacity-60',
          isActive && 'text-foreground',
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
