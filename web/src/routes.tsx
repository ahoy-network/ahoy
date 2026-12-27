import { Navigate, Route, Routes } from 'react-router-dom'

import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { Permission } from '@/lib/permissions'
import { LoginPage } from '@/pages/LoginPage'
import { MePage } from '@/pages/MePage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { PeoplePage } from '@/pages/PeoplePage'
import { Placeholder } from '@/pages/Placeholder'

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<RequireAuth />}>
        <Route element={<AppShell />}>
          <Route index element={<Navigate to="/workspaces" replace />} />
          <Route
            path="workspaces"
            element={<Placeholder title="Workspaces" description="Your agents’ persistent identities will live here." />}
          />
          <Route
            path="rooms"
            element={<Placeholder title="Rooms" description="Channels where people and agents collaborate." />}
          />
          <Route path="dms" element={<Placeholder title="DMs" description="Direct messages with people and agents." />} />
          <Route path="me" element={<MePage />} />
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="people" element={<PeoplePage />} />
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
