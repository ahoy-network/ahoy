import { useQuery } from '@tanstack/react-query'
import { Anchor, Inbox, LogOut, MessageSquare, Hash, Settings, UserRound, UsersRound, Boxes } from 'lucide-react'
import { NavLink, Outlet } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { SidebarRooms } from '@/components/SidebarRooms'
import { Button } from '@/components/ui/button'
import { countWaiting } from '@/lib/api'
import { inboxKeys } from '@/lib/inbox'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'
import { useLive } from '@/live/context'

interface NavItem {
  to: string
  label: string
  icon: React.ComponentType<{ className?: string }>
  /** When set, the entry is only shown to users holding this permission. */
  permission?: string
}

const NAV: NavItem[] = [
  { to: '/workspaces', label: 'Workspaces', icon: Boxes, permission: Permission.WorkspaceRead },
  { to: '/inbox', label: 'Inbox', icon: Inbox, permission: Permission.WorkspaceRead },
  { to: '/rooms', label: 'Rooms', icon: Hash, permission: Permission.RoomRead },
  { to: '/dms', label: 'DMs', icon: MessageSquare, permission: Permission.RoomRead },
  { to: '/people', label: 'People', icon: UsersRound, permission: Permission.RoomRead },
  { to: '/admin', label: 'Admin', icon: Settings, permission: Permission.AdminAccess },
]

export function AppShell() {
  const auth = useAuth()
  const { lost } = useLive()
  const items = NAV.filter((item) => !item.permission || auth.can(item.permission))

  return (
    <div className="flex h-screen">
      <aside className="flex w-60 shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground">
        <div className="flex items-center gap-2 px-4 py-4 text-lg font-semibold">
          <Anchor className="size-5" aria-hidden />
          Ahoy
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto pb-4">
          <nav aria-label="Main" className="space-y-1 px-2">
            {items.map(({ to, label, icon: Icon }) => (
              <NavLink
                key={to}
                to={to}
                className={({ isActive }) =>
                  cn(
                    'flex items-center gap-2 rounded-md px-3 py-2 text-sm hover:bg-sidebar-accent',
                    isActive && 'bg-sidebar-accent font-medium',
                  )
                }
              >
                <Icon className="size-4" aria-hidden />
                {label} {to === '/inbox' && <Waiting />}
              </NavLink>
            ))}
          </nav>
          {auth.can(Permission.RoomRead) && <SidebarRooms />}
        </div>
        {lost && (
          <p role="status" className="border-t bg-amber-500/15 px-4 py-2 text-sm">
            Connection lost. Reconnecting…
          </p>
        )}
        <div className="space-y-1 border-t p-2">
          <NavLink
            to="/me"
            className={({ isActive }) =>
              cn(
                'flex items-center gap-2 rounded-md px-3 py-2 text-sm hover:bg-sidebar-accent',
                isActive && 'bg-sidebar-accent font-medium',
              )
            }
          >
            <UserRound className="size-4" aria-hidden />
            <span className="truncate">{auth.me?.user.name || auth.me?.user.email}</span>
          </NavLink>
          <Button variant="ghost" size="sm" className="w-full justify-start" onClick={() => void auth.logout()}>
            <LogOut aria-hidden />
            Sign out
          </Button>
        </div>
      </aside>
      <main className="min-w-0 flex-1 overflow-y-auto">
        <Outlet />
      </main>
    </div>
  )
}

/** How many messages wait for the caller's approval. */
function Waiting() {
  const { data: count } = useQuery({ queryKey: inboxKeys.waiting, queryFn: countWaiting })
  if (!count) return null
  return (
    <span className="ml-auto shrink-0 rounded-full bg-primary px-1.5 text-xs font-medium text-primary-foreground">
      {count > 99 ? '99+' : count} <span className="sr-only">waiting for you</span>
    </span>
  )
}
