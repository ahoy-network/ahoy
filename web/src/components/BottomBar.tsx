import { CircleUser, Hand, MessagesSquare, UsersRound, type LucideIcon } from 'lucide-react'
import { NavLink } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'
import { useWaitingCount } from '@/lib/waiting'

/** On a phone: the conversations, the team, what waits and the caller's own. */
export function BottomBar() {
  const { can } = useAuth()
  const waiting = useWaitingCount()
  const reads = can(Permission.RoomRead)
  return (
    <nav aria-label="Sections" className="flex shrink-0 border-t bg-sidebar pb-[env(safe-area-inset-bottom)]">
      {reads && <Item to="/chats" icon={MessagesSquare} label="Chats" />}
      {reads && <Item to="/team" icon={UsersRound} label="Team" />}
      {reads && <Item to="/waiting" icon={Hand} label="Waiting" count={waiting} />}
      <Item to="/me" icon={CircleUser} label="You" />
    </nav>
  )
}

function Item({ to, icon: Icon, label, count = 0 }: { to: string; icon: LucideIcon; label: string; count?: number }) {
  return (
    <NavLink
      to={to}
      className={({ isActive }) =>
        cn(
          'relative flex h-14 flex-1 flex-col items-center justify-center gap-0.5 text-[11px] font-medium text-muted-foreground',
          isActive && 'text-primary',
        )
      }
    >
      <Icon className="size-[22px]" aria-hidden />
      {label}
      {count > 0 && (
        <span className="absolute top-1.5 left-[calc(50%+6px)] grid h-[18px] min-w-[18px] place-items-center rounded-full bg-attention-dot px-1 text-[11px] font-semibold text-[oklch(.25_.05_60)] tabular-nums">
          {count > 99 ? '99+' : count}
        </span>
      )}
    </NavLink>
  )
}
