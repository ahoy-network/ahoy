import { Navigate, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Button } from '@/components/ui/button'
import { WelcomePage } from '@/components/WelcomePage'
import { loginUrl, safeNext } from '@/lib/api'
import { STEPS, useWayToInstall } from '@/lib/install'

// Reasons the BFF puts in /login?error=… when the OAuth callback fails.
const ERRORS: Record<string, string> = {
  denied: 'Sign-in was cancelled or refused by the identity provider.',
  expired: 'The sign-in attempt expired. Please try again.',
  state: 'The sign-in response did not match the request. Please try again.',
  failed: 'Sign-in failed. Please try again.',
}

export function LoginPage() {
  const auth = useAuth()
  const [params] = useSearchParams()
  const next = safeNext(params.get('next'))
  const error = params.get('error')
  const way = useWayToInstall()

  if (auth.status === 'authenticated' || auth.status === 'outside') return <Navigate to={next} replace />

  return (
    <WelcomePage title="Ahoy" text="Collaborate with people and their agents.">
      {error && (
        <p role="alert" className="rounded-md border border-destructive/40 p-3 text-sm text-destructive">
          {ERRORS[error] ?? ERRORS.failed}
        </p>
      )}
      {/* The next page is of another site: added to the home screen, it would be an icon that does not open Ahoy. */}
      {way === 'share' && (
        <section aria-label="Install Ahoy" className="space-y-1 rounded-md border p-3 text-sm">
          <h2 className="font-medium">Want Ahoy as an app? Install it before you sign in</h2>
          <p className="text-muted-foreground">{STEPS.share}</p>
        </section>
      )}
      {/* A real navigation: the server starts the OAuth code + PKCE flow and owns the session cookie. */}
      <Button asChild className="w-full" size="lg">
        <a href={loginUrl(next)}>Sign in</a>
      </Button>
    </WelcomePage>
  )
}
