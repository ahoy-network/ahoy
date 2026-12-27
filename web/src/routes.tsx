import { Navigate, Outlet, Route, Routes } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { SettingsLayout } from '@/components/SettingsLayout'
import { Permission } from '@/lib/permissions'
import { LiveProvider } from '@/live/LiveProvider'
import { AdminPage } from '@/pages/AdminPage'
import { AgentContextPage } from '@/pages/AgentContextPage'
import { AgentInboxPage, AgentPage, AgentSettingsPage, NewAgentPage } from '@/pages/AgentPage'
import { InboxPage } from '@/pages/InboxPage'
import { InvitePage } from '@/pages/InvitePage'
import { LoginPage } from '@/pages/LoginPage'
import { MePage } from '@/pages/MePage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { RoomContextPage, RoomPage, RoomSettingsPage } from '@/pages/RoomPage'
import { RoomsPage } from '@/pages/RoomsPage'
import { TeamPage } from '@/pages/TeamPage'
import { WaitingPage } from '@/pages/WaitingPage'

function Shell() {
  return (
    <LiveProvider>
      <AppShell />
    </LiveProvider>
  )
}

function Padded() {
  return (
    <div className="p-8">
      <Outlet />
    </div>
  )
}

/** Where someone lands: among the team, if they may see it. */
function Home() {
  const { can } = useAuth()
  return <Navigate to={can(Permission.RoomRead) ? '/team' : '/me'} replace />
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
            <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
              <Route path="inbox" element={<InboxPage />} />
            </Route>
            <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
              <Route path="admin" element={<AdminPage />} />
            </Route>
          </Route>
          <Route element={<Padded />}>
            <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
              <Route path="workspaces/:id/context" element={<AgentContextPage />} />
            </Route>
            <Route element={<RequirePermission permission={Permission.RoomRead} />}>
              <Route path="people" element={<Navigate to="/team" replace />} />
              <Route path="rooms" element={<RoomsPage />} />
              <Route path="dms" element={<Navigate to="/team" replace />} />
              <Route path="waiting" element={<WaitingPage />} />
            </Route>
            <Route path="*" element={<NotFoundPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="rooms/:id" element={<RoomPage />} />
            <Route path="rooms/:id/settings" element={<RoomSettingsPage />} />
            <Route path="rooms/:id/context" element={<RoomContextPage />} />
            <Route path="dms/:id" element={<RoomPage />} />
            <Route path="team" element={<TeamPage />} />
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
