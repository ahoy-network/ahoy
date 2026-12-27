import { Anchor, LogOut, MessageSquare, Hash, Settings, UserRound, UsersRound, Boxes } from 'lucide-react'
import { NavLink, Outlet } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Button } from '@/components/ui/button'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'

interface NavItem {
  to: string
  label: string
  icon: React.ComponentType<{ className?: string }>
  /** When set, the entry is only shown to users holding this permission. */
  permission?: string
}

const NAV: NavItem[] = [
  { to: '/workspaces', label: 'Workspaces', icon: Boxes, permission: Permission.WorkspaceRead },
  { to: '/rooms', label: 'Rooms', icon: Hash, permission: Permission.RoomRead },
  { to: '/dms', label: 'DMs', icon: MessageSquare },
  { to: '/people', label: 'People', icon: UsersRound, permission: Permission.RoomRead },
  { to: '/admin', label: 'Admin', icon: Settings, permission: Permission.AdminAccess },
]

export function AppShell() {
  const auth = useAuth()
  const items = NAV.filter((item) => !item.permission || auth.can(item.permission))

  return (
    <div className="flex min-h-screen">
      <aside className="flex w-60 shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground">
        <div className="flex items-center gap-2 px-4 py-4 text-lg font-semibold">
          <Anchor className="size-5" aria-hidden />
          Ahoy
        </div>
        <nav aria-label="Main" className="flex-1 space-y-1 px-2">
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
              {label}
            </NavLink>
          ))}
        </nav>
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
      <main className="flex-1 p-8">
        <Outlet />
      </main>
    </div>
  )
}
