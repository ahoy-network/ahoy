import { Anchor } from 'lucide-react'
import { Navigate, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { loginUrl, safeNext } from '@/lib/api'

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

  if (auth.status === 'authenticated') return <Navigate to={next} replace />

  return (
    <div className="flex min-h-screen items-center justify-center bg-muted p-6">
      <Card className="w-full max-w-sm">
        <CardHeader className="items-center text-center">
          <Anchor className="size-8" aria-hidden />
          <CardTitle className="text-2xl">Ahoy</CardTitle>
          <CardDescription>Collaborate with people and their agents.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {error && (
            <p role="alert" className="rounded-md border border-destructive/40 p-3 text-sm text-destructive">
              {ERRORS[error] ?? ERRORS.failed}
            </p>
          )}
          {/* A real navigation: the server starts the OAuth code + PKCE flow and owns the session cookie. */}
          <Button asChild className="w-full" size="lg">
            <a href={loginUrl(next)}>Sign in</a>
          </Button>
        </CardContent>
      </Card>
    </div>
  )
}
