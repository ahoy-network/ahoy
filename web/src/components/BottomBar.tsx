import { Bell, CircleUser, MessagesSquare, UsersRound, type LucideIcon } from 'lucide-react'
import { NavLink, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { useActivityCount } from '@/lib/activity'
import { useGoBack } from '@/lib/back'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'

/**
 * On a phone: the conversations, what is for the caller, the people and the caller's own. The conversations are under
 * the others, which take the place of one another: from any of them the way back goes there.
 */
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
  const { pathname } = useLocation()
  const goBack = useGoBack(to, { far: true })
  return (
    <NavLink
      to={to}
      replace={pathname !== '/chats'}
      onClick={goBack}
      className={({ isActive }) =>
        cn(
          'relative flex h-14 flex-1 flex-col items-center justify-center gap-0.5 text-[11px] font-medium text-faint select-none [-webkit-touch-callout:none] active:opacity-60',
          isActive && 'text-foreground',
        )
      }
    >
      <Icon className="size-6" aria-hidden />
      {label}
      {count > 0 && (
        <span className="absolute top-1.5 left-[calc(50%+6px)] grid h-[18px] min-w-[18px] place-items-center rounded-full bg-primary px-1 text-[10px] font-semibold text-primary-foreground tabular-nums">
          {count > 99 ? '99+' : count}
        </span>
      )}
    </NavLink>
  )
}
