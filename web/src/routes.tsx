import { MessageCircle } from 'lucide-react'
import { useEffect } from 'react'
import { Navigate, Outlet, Route, Routes } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { RequireAuth, RequirePermission } from '@/auth/guards'
import { AppShell } from '@/components/AppShell'
import { Rest } from '@/components/Rest'
import { ServerSettingsLayout, SettingsLayout } from '@/components/SettingsLayout'
import { Sidebar } from '@/components/Sidebar'
import { useNarrow } from '@/lib/media'
import { useDocked, useStrip } from '@/lib/strip'
import { Permission } from '@/lib/permissions'
import { rememberServer } from '@/lib/server'
import { LiveProvider } from '@/live/LiveProvider'
import { LoginPage } from '@/pages/LoginPage'
import { MessagesPage } from '@/pages/MessagesPage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { RoomContextPage, RoomPanelPage, RoomPage, RoomSettingsPage } from '@/pages/RoomPage'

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

/** Where someone lands: among their conversations, if they may see them. */
function Home() {
  const { can } = useAuth()
  return <Navigate to={can(Permission.RoomRead) ? '/chats' : '/me'} replace />
}

/**
 * On a phone, the conversations are a page of their own; elsewhere they are always beside, and this is what is for the caller. The
 * address stays, so that a phone that unfolds has the list again when it is closed.
 */
function Chats() {
  const narrow = useNarrow()
  const strip = useStrip()
  if (!narrow) return <Rest part="ActivityPage" />
  return (
    <div className="flex min-h-80 flex-1">
      <Sidebar full you={!strip} />
    </div>
  )
}

/** A section of the bar. Where its list is beside the page, here goes what is opened from it. */
function Listed() {
  if (!useDocked()) return <Outlet />
  return (
    <div className="flex h-full flex-col items-center justify-center p-5 text-center">
      <MessageCircle className="mb-3 size-9 text-faint" strokeWidth={1.75} aria-hidden />
      <p className="text-lg font-semibold">Select a conversation</p>
      <p className="mt-0.5 text-sm text-muted-foreground">Choose one from the list to open it here.</p>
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
          </Route>
          <Route element={<RequirePermission permission={Permission.AdminAccess} />}>
            <Route element={<ServerSettingsLayout />}>
              <Route path="admin" element={<Rest part="AdminPage" />} />
              <Route path="admin/invitations" element={<Rest part="ServerInvitationsPage" />} />
              <Route path="admin/members" element={<Rest part="ServerMembersPage" />} />
              <Route path="admin/bots" element={<Rest part="ServerBotsPage" />} />
              <Route path="admin/tools" element={<Rest part="ServerToolsPage" />} />
              <Route path="admin/connectors" element={<Rest part="ServerConnectorsPage" />} />
              <Route path="admin/connectors/:id" element={<Rest part="ServerConnectorPage" />} />
              <Route path="admin/machines" element={<Rest part="ServerMachinesPage" />} />
            </Route>
            <Route path="admin/bots/new" element={<Rest part="NewBotPage" />} />
          </Route>
          <Route element={<Padded />}>
            <Route element={<RequirePermission permission={Permission.RoomRead} />}>
              {/* Where the people of the server were: now they are found when one writes to them. */}
              <Route path="team" element={<Navigate to="/chats" replace />} />
              <Route path="people" element={<Navigate to="/chats" replace />} />
              <Route path="dms" element={<Navigate to="/chats" replace />} />
            </Route>
            <Route path="*" element={<NotFoundPage />} />
          </Route>
          <Route element={<RequirePermission permission={Permission.RoomRead} />}>
            <Route path="rooms" element={<Rest part="RoomsPage" />} />
            {/* Where notices sent before there was an activity go. */}
            <Route path="waiting" element={<Navigate to="/activity" replace />} />
            {/* What waited for the caller there is in the activity, and what each agent got, in its page. */}
            <Route path="inbox" element={<Navigate to="/activity?show=needs" replace />} />
            <Route path="threads" element={<Navigate to="/activity?show=threads" replace />} />
            <Route path="rooms/:id" element={<RoomPage />} />
            <Route path="rooms/:id/settings" element={<RoomSettingsPage />} />
            <Route path="rooms/:id/context" element={<RoomContextPage />} />
            <Route path="rooms/:id/panels/:source/:page" element={<RoomPanelPage />} />
            <Route path="dms/:id" element={<RoomPage />} />
            <Route element={<Listed />}>
              <Route path="chats" element={<Chats />} />
              <Route path="messages" element={<MessagesPage />} />
              <Route path="activity" element={<Rest part="ActivityPage" />} />
            </Route>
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
