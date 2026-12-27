import { NavLink, Outlet } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Permission } from '@/lib/permissions'
import { cn } from '@/lib/utils'

const TABS = [
  { to: '/me', label: 'Account' },
  { to: '/workspaces', label: 'Agents', permission: Permission.WorkspaceRead },
  { to: '/inbox', label: 'Inbox', permission: Permission.WorkspaceRead },
  { to: '/admin', label: 'Admin', permission: Permission.AdminAccess },
]

/** What the gear opens: the caller's account, agents and inbox, and the team's administration. */
export function SettingsLayout() {
  const { can } = useAuth()
  return (
    <div className="p-8">
      <nav aria-label="Settings" className="mb-8 flex max-w-3xl gap-1 border-b">
        {TABS.filter((t) => !t.permission || can(t.permission)).map((t) => (
          <NavLink
            key={t.to}
            to={t.to}
            className={({ isActive }) =>
              cn(
                '-mb-px border-b-2 border-transparent px-3 pb-2.5 text-sm font-medium text-muted-foreground hover:text-foreground',
                isActive && 'border-primary text-foreground',
              )
            }
          >
            {t.label}
          </NavLink>
        ))}
      </nav>
      <Outlet />
    </div>
  )
}
