import { useEffect } from 'react'
import { Navigate, Outlet, Route, Routes } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { ServerSettingsLayout, SettingsLayout } from '@/components/SettingsLayout'
import { Sidebar } from '@/components/Sidebar'
import { useNarrow, useTouch } from '@/lib/media'
import { Permission } from '@/lib/permissions'
import { rememberServer } from '@/lib/server'
import { LiveProvider } from '@/live/LiveProvider'
import { ActivityPage } from '@/pages/ActivityPage'
import { AdminPage } from '@/pages/AdminPage'
import { AgentInboxPage, AgentPage, AgentSettingsPage, BotActivityPage, NewAgentPage } from '@/pages/AgentPage'
import { ConnectionsPage } from '@/pages/ConnectionsPage'
import { InboxPage } from '@/pages/InboxPage'
import { InvitePage } from '@/pages/InvitePage'
import { LoginPage } from '@/pages/LoginPage'
import { MePage } from '@/pages/MePage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { RoomContextPage, RoomPanelPage, RoomPage, RoomSettingsPage } from '@/pages/RoomPage'
import { RoomsPage } from '@/pages/RoomsPage'
import { NewBotPage, ServerBotsPage } from '@/pages/ServerBotsPage'
import { ServerConnectorPage } from '@/pages/ServerConnectorPage'
import { ServerConnectorsPage } from '@/pages/ServerConnectorsPage'
import { ServerInvitationsPage } from '@/pages/ServerInvitationsPage'
import { ServerMachinesPage } from '@/pages/ServerMachinesPage'
import { ServerMembersPage } from '@/pages/ServerMembersPage'
import { TeamPage } from '@/pages/TeamPage'

function Shell() {
  const { me } = useAuth()
  const slug = me?.tenant.slug
  useEffect(() => {
    if (slug) rememberServer(slug)
  }, [slug])
  return (
    <LiveProvider>
      <AppShell />
    </LiveProvider>
  )
}

function Padded() {
  return (
    <div className="p-5">
      <Outlet />
    </div>
  )
}

/** Where someone lands: among the team, or their conversations with a phone, if they may see them. */
function Home() {
  const { can } = useAuth()
  const narrow = useNarrow()
  const touch = useTouch()
  return <Navigate to={!can(Permission.RoomRead) ? '/me' : narrow || touch ? '/chats' : '/team'} replace />
}

/**
 * On a phone, the conversations are a page of their own; elsewhere they are always beside, and this is the team. The
 * address stays, so that a phone that unfolds has the list again when it is closed.
 */
function Chats() {
  const narrow = useNarrow()
  if (!narrow) return <TeamPage />
  return (
    <div className="flex min-h-80 flex-1">
      <Sidebar full />
    </div>
  )
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/invite" element={<InvitePage />} />
      <Route element={<RequireAuth />}>
        <Route element={<Shell />}>
          <Route index element={<Home />} />
          <Route element={<SettingsLayout />}>
            <Route path="me" element={<MePage />} />
            <Route path="connections" element={<ConnectionsPage />} />
            <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
              <Route path="inbox" element={<InboxPage />} />
            </Route>
          </Route>
          <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
            <Route element={<ServerSettingsLayout />}>
              <Route path="admin" element={<AdminPage />} />
              <Route path="admin/invitations" element={<ServerInvitationsPage />} />
              <Route path="admin/members" element={<ServerMembersPage />} />
              <Route path="admin/bots" element={<ServerBotsPage />} />
              <Route path="admin/connectors" element={<ServerConnectorsPage />} />
              <Route path="admin/connectors/:id" element={<ServerConnectorPage />} />
              <Route path="admin/machines" element={<ServerMachinesPage />} />
            </Route>
            <Route path="admin/bots/new" element={<NewBotPage />} />
          </Route>
          <Route element={<Padded />}>
            <Route element={<RequirePermission permission={Permission.RoomRead} />}>
              <Route path="people" element={<Navigate to="/team" replace />} />
              <Route path="dms" element={<Navigate to="/team" replace />} />
            </Route>
            <Route path="*" element={<NotFoundPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="rooms" element={<RoomsPage />} />
            <Route path="activity" element={<ActivityPage />} />
            {/* Where notices sent before there was an activity go. */}
            <Route path="waiting" element={<Navigate to="/activity" replace />} />
            <Route path="threads" element={<Navigate to="/activity?show=threads" replace />} />
            <Route path="rooms/:id" element={<RoomPage />} />
            <Route path="rooms/:id/settings" element={<RoomSettingsPage />} />
            <Route path="rooms/:id/context" element={<RoomContextPage />} />
            <Route path="rooms/:id/panels/:source/:page" element={<RoomPanelPage />} />
            <Route path="dms/:id" element={<RoomPage />} />
            <Route path="team" element={<TeamPage />} />
            <Route path="chats" element={<Chats />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.WorkspaceWrite} />}>
            <Route path="agents/new" element={<NewAgentPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
            <Route path="agents/:id" element={<AgentPage />} />
            <Route path="agents/:id/activity" element={<BotActivityPage />} />
            <Route path="agents/:id/inbox" element={<AgentInboxPage />} />
            <Route path="agents/:id/settings" element={<AgentSettingsPage />} />
          </Route>
        </Route>
      </Route>
    </Routes>
  )
}
