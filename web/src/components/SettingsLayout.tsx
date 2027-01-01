import { Outlet } from 'react-router-dom'

import { BackButton } from '@/components/BackButton'
import { Page } from '@/components/Page'
import { Tabs } from '@/components/Tabs'

const TABS = [
  { to: '/me', label: 'Account' },
  { to: '/connections', label: 'Connections' },
]

/** What the gear opens, or the face of the caller on a phone: the caller's account and where they are connected. */
export function SettingsLayout() {
  return (
    <Page title="Settings" back={<BackButton />} tabs={<Tabs label="Settings" tabs={TABS} />}>
      <Outlet />
    </Page>
  )
}

const SERVER_TABS = [
  { to: '/admin', label: 'General' },
  { to: '/admin/invitations', label: 'Invitations' },
  { to: '/admin/members', label: 'Members' },
  { to: '/admin/bots', label: 'Bots' },
  { to: '/admin/tools', label: 'Tools' },
  { to: '/admin/connectors', label: 'Connectors' },
  { to: '/admin/machines', label: 'Machines' },
]

/** The administration of the server, which its menu opens. */
export function ServerSettingsLayout() {
  return (
    <Page title="Server settings" back={<BackButton />} tabs={<Tabs label="Server settings" tabs={SERVER_TABS} />}>
      <Outlet />
    </Page>
  )
}
