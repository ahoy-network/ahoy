import { Outlet } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Page } from '@/components/Page'
import { Tabs } from '@/components/Tabs'
import { Permission } from '@/lib/permissions'

const TABS = [
  { to: '/me', label: 'Account' },
  { to: '/inbox', label: 'Inbox', permission: Permission.WorkspaceRead },
  { to: '/admin', label: 'Admin', permission: Permission.AdminAccess },
]

/** What the gear opens: the caller's account and inbox, and the server's administration. */
export function SettingsLayout() {
  const { can } = useAuth()
  return (
    <Page title="Settings" tabs={<Tabs label="Settings" tabs={TABS.filter((t) => !t.permission || can(t.permission))} />}>
      <Outlet />
    </Page>
  )
}
