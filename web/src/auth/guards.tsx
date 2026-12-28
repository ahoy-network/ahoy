import { Navigate, Outlet, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Button } from '@/components/ui/button'
import { OutsidePage } from '@/pages/OutsidePage'

function Centered({ children }: { children: React.ReactNode }) {
  return <div className="flex min-h-screen items-center justify-center p-6 text-center">{children}</div>
}

/** Renders child routes only for a signed-in user; otherwise goes to /login. */
export function RequireAuth() {
  const auth = useAuth()
  const location = useLocation()

  if (auth.status === 'loading') {
    return (
      <Centered>
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      </Centered>
    )
  }
  if (auth.status === 'error') {
    return (
      <Centered>
        <div className="space-y-3">
          <p role="alert" className="font-medium">
            Could not reach the Ahoy server.
          </p>
          <p className="text-sm text-muted-foreground">{auth.error?.message}</p>
          <Button variant="outline" onClick={auth.retry}>
            Try again
          </Button>
        </div>
      </Centered>
    )
  }
  if (auth.status === 'outside') return <OutsidePage />
  if (auth.status === 'anonymous') {
    const next = location.pathname + location.search
    return <Navigate to={`/login?next=${encodeURIComponent(next)}`} replace />
  }
  return <Outlet />
}

/** Renders child routes only when the user holds `permission`; otherwise shows a 403 page. */
export function RequirePermission({ permission }: { permission: string }) {
  const auth = useAuth()
  if (!auth.can(permission)) {
    return (
      <div role="alert" className="space-y-1">
        <h1 className="text-base font-semibold">Not allowed</h1>
        <p className="text-muted-foreground">You don’t have permission to view this page.</p>
      </div>
    )
  }
  return <Outlet />
}
