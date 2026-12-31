import { useEffect } from 'react'
import { Navigate, Outlet, Route, Routes } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { Rest } from '@/components/Rest'
import { ServerSettingsLayout, SettingsLayout } from '@/components/SettingsLayout'
import { Sidebar } from '@/components/Sidebar'
import { useNarrow, useTouch } from '@/lib/media'
import { Permission } from '@/lib/permissions'
import { rememberServer } from '@/lib/server'
import { LiveProvider } from '@/live/LiveProvider'
import { LoginPage } from '@/pages/LoginPage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { RoomContextPage, RoomPanelPage, RoomPage, RoomSettingsPage } from '@/pages/RoomPage'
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
      <Route path="/invite" element={<Rest part="InvitePage" />} />
      <Route element={<RequireAuth />}>
        <Route element={<Shell />}>
          <Route index element={<Home />} />
          <Route element={<SettingsLayout />}>
            <Route path="me" element={<Rest part="MePage" />} />
            <Route path="connections" element={<Rest part="ConnectionsPage" />} />
            <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
              <Route path="inbox" element={<Rest part="InboxPage" />} />
            </Route>
          </Route>
          <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
            <Route element={<ServerSettingsLayout />}>
              <Route path="admin" element={<Rest part="AdminPage" />} />
              <Route path="admin/invitations" element={<Rest part="ServerInvitationsPage" />} />
              <Route path="admin/members" element={<Rest part="ServerMembersPage" />} />
              <Route path="admin/bots" element={<Rest part="ServerBotsPage" />} />
              <Route path="admin/connectors" element={<Rest part="ServerConnectorsPage" />} />
              <Route path="admin/connectors/:id" element={<Rest part="ServerConnectorPage" />} />
              <Route path="admin/machines" element={<Rest part="ServerMachinesPage" />} />
            </Route>
            <Route path="admin/bots/new" element={<Rest part="NewBotPage" />} />
          </Route>
          <Route element={<Padded />}>
            <Route element={<RequirePermission permission={Permission.RoomRead} />}>
              <Route path="people" element={<Navigate to="/team" replace />} />
              <Route path="dms" element={<Navigate to="/team" replace />} />
            </Route>
            <Route path="*" element={<NotFoundPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="rooms" element={<Rest part="RoomsPage" />} />
            <Route path="activity" element={<Rest part="ActivityPage" />} />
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
            <Route path="agents/new" element={<Rest part="NewAgentPage" />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
            <Route path="agents/:id" element={<Rest part="AgentPage" />} />
            <Route path="agents/:id/activity" element={<Rest part="BotActivityPage" />} />
            <Route path="agents/:id/inbox" element={<Rest part="AgentInboxPage" />} />
            <Route path="agents/:id/settings" element={<Rest part="AgentSettingsPage" />} />
          </Route>
        </Route>
      </Route>
    </Routes>
  )
}
