import { ChevronLeft } from 'lucide-react'
import { Outlet, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { BackLink } from '@/components/BackLink'
import { Page } from '@/components/Page'
import { Tabs } from '@/components/Tabs'
import { useNarrow } from '@/lib/media'
import { cameFrom } from '@/lib/motion'
import { Permission } from '@/lib/permissions'

const TABS = [
  { to: '/me', label: 'Account' },
  { to: '/connections', label: 'Connections' },
]

/** What the gear opens, or the face of the caller on a phone: the caller's account and where they are connected. */
export function SettingsLayout() {
  const { can } = useAuth()
  const { key } = useLocation()
  // Whoever may not read has nothing else.
  const back = useNarrow() && can(Permission.RoomRead) && (
    <BackLink
      to={cameFrom(key) ?? '/chats'}
      aria-label="Back"
      className="-ml-3 -mr-2 grid size-11 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-hover active:bg-selected"
    >
      <ChevronLeft className="size-6" aria-hidden />
    </BackLink>
  )
  return (
    <Page title="Settings" back={back} tabs={<Tabs label="Settings" tabs={TABS} />}>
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
    <Page title="Server settings" tabs={<Tabs label="Server settings" tabs={SERVER_TABS} />}>
      <Outlet />
    </Page>
  )
}
