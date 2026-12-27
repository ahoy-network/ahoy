import { Navigate, Outlet, Route, Routes } from 'react-router-dom'

import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { Permission } from '@/lib/permissions'
import { LiveProvider } from '@/live/LiveProvider'
import { AgentContextPage } from '@/pages/AgentContextPage'
import { DMsPage } from '@/pages/DMsPage'
import { InboxPage } from '@/pages/InboxPage'
import { LoginPage } from '@/pages/LoginPage'
import { MePage } from '@/pages/MePage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { PeoplePage } from '@/pages/PeoplePage'
import { Placeholder } from '@/pages/Placeholder'
import { RoomContextPage, RoomDetailsPage, RoomPage } from '@/pages/RoomPage'
import { RoomsPage } from '@/pages/RoomsPage'
import { WorkspacesPage } from '@/pages/WorkspacesPage'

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

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<RequireAuth />}>
        <Route element={<Shell />}>
          <Route index element={<Navigate to="/workspaces" replace />} />
          <Route element={<Padded />}>
            <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
              <Route path="workspaces" element={<WorkspacesPage />} />
              <Route path="workspaces/:id/context" element={<AgentContextPage />} />
              <Route path="inbox" element={<InboxPage />} />
            </Route>
            <Route path="me" element={<MePage />} />
            <Route element={<RequirePermission permission={Permission.RoomRead} />}>
              <Route path="people" element={<PeoplePage />} />
              <Route path="rooms" element={<RoomsPage />} />
              <Route path="dms" element={<DMsPage />} />
            </Route>
            <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
              <Route
                path="admin"
                element={<Placeholder title="Admin" description="Tenant administration will live here." />}
              />
            </Route>
            <Route path="*" element={<NotFoundPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="rooms/:id" element={<RoomPage />} />
            <Route path="rooms/:id/details" element={<RoomDetailsPage />} />
            <Route path="rooms/:id/context" element={<RoomContextPage />} />
            <Route path="dms/:id" element={<RoomPage />} />
          </Route>
        </Route>
      </Route>
    </Routes>
  )
}
