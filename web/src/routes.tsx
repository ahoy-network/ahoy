import { useEffect } from 'react'
import { Navigate, Outlet, Route, Routes } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { BotMachine } from '@/components/BotMachine'
import { ServerSettingsLayout, SettingsLayout } from '@/components/SettingsLayout'
import { Sidebar } from '@/components/Sidebar'
import { useNarrow } from '@/lib/media'
import { Permission } from '@/lib/permissions'
import { rememberServer } from '@/lib/server'
import { LiveProvider } from '@/live/LiveProvider'
import { AdminPage } from '@/pages/AdminPage'
import { AgentContextPage } from '@/pages/AgentContextPage'
import { AgentInboxPage, AgentPage, AgentSettingsPage, NewAgentPage } from '@/pages/AgentPage'
import { BotsLayout, BotsPage, NewBotPage } from '@/pages/BotsPage'
import { ConnectionsPage } from '@/pages/ConnectionsPage'
import { InboxPage } from '@/pages/InboxPage'
import { InvitePage } from '@/pages/InvitePage'
import { LoginPage } from '@/pages/LoginPage'
import { MePage } from '@/pages/MePage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { RoomContextPage, RoomPage, RoomSettingsPage } from '@/pages/RoomPage'
import { RoomsPage } from '@/pages/RoomsPage'
import { ServerInvitationsPage } from '@/pages/ServerInvitationsPage'
import { ServerMembersPage } from '@/pages/ServerMembersPage'
import { TeamPage } from '@/pages/TeamPage'
import { WaitingPage } from '@/pages/WaitingPage'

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

/** Where someone lands: among the team, or their conversations on a phone, if they may see them. */
function Home() {
  const { can } = useAuth()
  const narrow = useNarrow()
  return <Navigate to={!can(Permission.RoomRead) ? '/me' : narrow ? '/chats' : '/team'} replace />
}

/** On a phone, the conversations are a page of their own; elsewhere they are always beside. */
function Chats() {
  const narrow = useNarrow()
  if (!narrow) return <Navigate to="/team" replace />
  return (
    <div className="flex h-full">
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
            </Route>
          </Route>
          <Route element={<RequirePermission permission={Permission.TeamRead} />}>
            <Route element={<BotsLayout />}>
              <Route path="bots" element={<BotsPage />} />
              <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
                <Route path="bots/machine" element={<BotMachine />} />
              </Route>
            </Route>
          </Route>
          <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
            <Route path="bots/new" element={<NewBotPage />} />
          </Route>
          <Route element={<Padded />}>
            <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
              <Route path="workspaces/:id/context" element={<AgentContextPage />} />
            </Route>
            <Route element={<RequirePermission permission={Permission.RoomRead} />}>
              <Route path="people" element={<Navigate to="/team" replace />} />
              <Route path="dms" element={<Navigate to="/team" replace />} />
            </Route>
            <Route path="*" element={<NotFoundPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="rooms" element={<RoomsPage />} />
            <Route path="waiting" element={<WaitingPage />} />
            <Route path="rooms/:id" element={<RoomPage />} />
            <Route path="rooms/:id/settings" element={<RoomSettingsPage />} />
            <Route path="rooms/:id/context" element={<RoomContextPage />} />
            <Route path="dms/:id" element={<RoomPage />} />
            <Route path="team" element={<TeamPage />} />
            <Route path="chats" element={<Chats />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.WorkspaceWrite} />}>
            <Route path="agents/new" element={<NewAgentPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
            <Route path="agents/:id" element={<AgentPage />} />
            <Route path="agents/:id/inbox" element={<AgentInboxPage />} />
            <Route path="agents/:id/settings" element={<AgentSettingsPage />} />
          </Route>
        </Route>
      </Route>
    </Routes>
  )
}
