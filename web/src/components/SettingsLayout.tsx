import { Outlet } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Page } from '@/components/Page'
import { Tabs } from '@/components/Tabs'
import { Permission } from '@/lib/permissions'

const TABS = [
  { to: '/me', label: 'Account' },
  { to: '/connections', label: 'Connections' },
  { to: '/inbox', label: 'Inbox', permission: Permission.WorkspaceRead },
]

/** What the gear opens: the caller's account, where they are connected and their inbox. */
export function SettingsLayout() {
  const { can } = useAuth()
  return (
    <Page title="Settings" tabs={<Tabs label="Settings" tabs={TABS.filter((t) => !t.permission || can(t.permission))} />}>
      <Outlet />
    </Page>
  )
}

const SERVER_TABS = [
  { to: '/admin', label: 'General' },
  { to: '/admin/invitations', label: 'Invitations' },
  { to: '/admin/members', label: 'Members' },
  { to: '/admin/bots', label: 'Bots' },
  { to: '/admin/connectors', label: 'Connectors' },
  { to: '/admin/machines', label: 'Machines' },
]

/** The administration of the server, which its menu opens. */
export function ServerSettingsLayout() {
  return (
    <Page title="Server settings" tabs={<Tabs label="Server settings" tabs={SERVER_TABS} />}>
      <Outlet />
    </Page>
  )
}
