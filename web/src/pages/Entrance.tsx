import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { Navigate, Route, Routes, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Button } from '@/components/ui/button'
import { FormError } from '@/components/Field'
import { Rest } from '@/components/Rest'
import { WelcomePage } from '@/components/WelcomePage'
import { accountKey, ApiError, fetchAccount, type Server } from '@/lib/api'
import { lastServer, serverPath } from '@/lib/server'
import { LoginPage } from '@/pages/LoginPage'
import { OutsidePage } from '@/pages/OutsidePage'

/** The addresses of no server: signing in, invitations, and the way to one. */
export function Entrance({ go = (to: string) => window.location.replace(to) }: { go?: (to: string) => void }) {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/invite" element={<Rest part="InvitePage" />} />
      <Route path="*" element={<ToServer go={go} />} />
    </Routes>
  )
}

function ToServer({ go }: { go: (to: string) => void }) {
  const { me } = useAuth()
  const { pathname, search, hash } = useLocation()
  const account = useQuery({ queryKey: accountKey, queryFn: fetchAccount })
  const teams = account.data?.teams
  const path = pathname + search + hash
  // An address without a server is of the one they signed in to.
  const wanted = pathname === '/' ? lastServer() : me?.tenant.slug
  const target: Server | undefined = teams?.find((t) => t.slug === wanted) ?? teams?.[0]
  const to = target && serverPath(path, target.slug)

  useEffect(() => {
    if (to) go(to)
  }, [to, go])

  if (account.error instanceof ApiError && account.error.status === 401) {
    return <Navigate to={`/login?next=${encodeURIComponent(path)}`} replace />
  }
  if (account.isError) {
    return (
      <WelcomePage title="Ahoy">
        <FormError error={account.error} />
        <Button variant="outline" className="w-full" onClick={() => void account.refetch()}>
          Try again
        </Button>
      </WelcomePage>
    )
  }
  if (teams?.length === 0) return <OutsidePage />
  return (
    <p role="status" className="flex min-h-screen items-center justify-center text-muted-foreground">
      Loading…
    </p>
  )
}
