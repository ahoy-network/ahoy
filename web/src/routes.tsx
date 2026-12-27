import { Navigate, Route, Routes } from 'react-router-dom'

import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { Permission } from '@/lib/permissions'
import { LoginPage } from '@/pages/LoginPage'
import { MePage } from '@/pages/MePage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { PeoplePage } from '@/pages/PeoplePage'
import { Placeholder } from '@/pages/Placeholder'
import { RoomPage } from '@/pages/RoomPage'
import { RoomsPage } from '@/pages/RoomsPage'
import { WorkspacesPage } from '@/pages/WorkspacesPage'

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<RequireAuth />}>
        <Route element={<AppShell />}>
          <Route index element={<Navigate to="/workspaces" replace />} />
          <Route element={<RequirePermission permission={Permission.WorkspaceRead} />}>
            <Route path="workspaces" element={<WorkspacesPage />} />
          </Route>
          <Route path="dms" element={<Placeholder title="DMs" description="Direct messages with people and agents." />} />
          <Route path="me" element={<MePage />} />
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="people" element={<PeoplePage />} />
            <Route path="rooms" element={<RoomsPage />} />
            <Route path="rooms/:id" element={<RoomPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
            <Route
              path="admin"
              element={<Placeholder title="Admin" description="Tenant administration will live here." />}
            />
          </Route>
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Route>
    </Routes>
  )
}
