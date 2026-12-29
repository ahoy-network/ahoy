import { useMutation, useQuery } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'

import { useAuth } from '@/auth/context'
import { ServerLogo } from '@/components/Avatar'
import { AcceptForm } from '@/components/AcceptForm'
import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { WelcomePage } from '@/components/WelcomePage'
import {
  accountKey,
  ApiError,
  fetchAccount,
  joinServer,
  loginUrl,
  previewInvitation,
  previewServerLink,
  signUpByLink,
  type InvitationPreview,
  type LinkPreview,
} from '@/lib/api'
import { greet } from '@/lib/hello'
import { forgetInvite } from '@/lib/invite'
import { serverPath, visit } from '@/lib/server'

/** Where an invitation to a server leads: 'join' is a link that anyone may use, and 'server' is for one email. */
export function JoinPage({ kind, token }: { kind: 'join' | 'server'; token: string }) {
  return kind === 'join' ? <WithLink token={token} /> : <WithEmail token={token} />
}

function arrive(slug: string) {
  forgetInvite()
  greet(slug, 'joined')
  visit(slug)
}

function Welcome({ to, children }: { to: Pick<LinkPreview, 'team' | 'logo' | 'inviter'>; children: ReactNode }) {
  return (
    <WelcomePage
      title={`Join ${to.team}`}
      text={to.inviter && `${to.inviter} invites you.`}
      logo={<ServerLogo name={to.team} src={to.logo} size={48} />}
    >
      {children}
    </WelcomePage>
  )
}

/** While the invitation is read, or when it cannot be used. */
function Unread({ error, retry }: { error: Error | null; retry: () => void }) {
  const final = error instanceof ApiError && error.status < 500
  return (
    <WelcomePage title="You’re invited to Ahoy">
      {!error && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      <FormError error={error} />
      {error &&
        (final ? (
          <Button asChild variant="outline" className="w-full">
            <a href="/" onClick={forgetInvite}>
              Go to Ahoy
            </a>
          </Button>
        ) : (
          <Button variant="outline" className="w-full" onClick={retry}>
            Try again
          </Button>
        ))}
    </WelcomePage>
  )
}

function SignIn({ next, children = 'Sign in' }: { next: string; children?: ReactNode }) {
  return (
    <Button asChild className="w-full" size="lg">
      <a href={loginUrl(next)}>{children}</a>
    </Button>
  )
}

/** Whether someone is signed in, to this server or to any other. */
function useSignedIn(): boolean | undefined {
  const { status } = useAuth()
  if (status === 'loading' || status === 'error') return undefined
  return status !== 'anonymous'
}

function WithLink({ token }: { token: string }) {
  const auth = useAuth()
  const signedIn = useSignedIn()
  const preview = useQuery({ queryKey: ['invitation', 'link', token], queryFn: () => previewServerLink(token) })
  if (!preview.data) return <Unread error={preview.error} retry={() => void preview.refetch()} />
  if (auth.status === 'error') return <Unread error={auth.error} retry={auth.retry} />
  return (
    <Welcome to={preview.data}>
      {signedIn && <Enter token={token} to={preview.data} />}
      {signedIn === false && <NewHere token={token} to={preview.data} />}
    </Welcome>
  )
}

function Enter({ token, to }: { token: string; to: LinkPreview }) {
  const { logout } = useAuth()
  const account = useQuery({ queryKey: accountKey, queryFn: fetchAccount })
  const join = useMutation({ mutationFn: () => joinServer(token), onSuccess: (server) => arrive(server.slug) })
  const signOut = useMutation({ mutationFn: logout })
  if (account.data?.teams.some((t) => t.slug === to.slug)) {
    return (
      <>
        <p className="text-sm text-muted-foreground">You are already in this server.</p>
        <Button asChild className="w-full" size="lg">
          <a href={serverPath('/', to.slug)} onClick={forgetInvite}>
            Open {to.team}
          </a>
        </Button>
      </>
    )
  }
  return (
    <>
      {account.data && (
        <p className="text-sm text-muted-foreground">
          You join as {account.data.user.email || account.data.user.name}.
        </p>
      )}
      <Button className="w-full" size="lg" disabled={join.isPending || join.isSuccess} onClick={() => join.mutate()}>
        Join the server
      </Button>
      <Button variant="ghost" className="w-full" disabled={signOut.isPending} onClick={() => signOut.mutate()}>
        Use another account
      </Button>
      <FormError error={join.error ?? account.error ?? signOut.error} />
    </>
  )
}

function NewHere({ token, to }: { token: string; to: LinkPreview }) {
  const [email, setEmail] = useState('')
  const send = useMutation({ mutationFn: () => signUpByLink(token, email) })
  if (send.isSuccess) {
    return (
      <p role="status">
        We sent an email to {email}. Open the link in it to create your account and join {to.team}.
      </p>
    )
  }
  return (
    <>
      <SignIn next="/invite">Sign in to join</SignIn>
      {to.sign_up ? (
        <form
          aria-label="Create an account"
          className="space-y-3 border-t pt-4"
          onSubmit={(e) => {
            e.preventDefault()
            send.mutate()
          }}
        >
          <Field label="New to Ahoy? Your email">
            {(p) => (
              <Input
                {...p}
                type="email"
                required
                autoComplete="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
              />
            )}
          </Field>
          <Button type="submit" variant="outline" className="w-full" disabled={send.isPending}>
            Create an account
          </Button>
          <FormError error={send.error} />
        </form>
      ) : (
        <p className="text-sm text-muted-foreground">
          New to Ahoy? Ask {to.inviter || 'whoever sent you this link'} to invite your email address.
        </p>
      )}
    </>
  )
}

function WithEmail({ token }: { token: string }) {
  const signedIn = useSignedIn()
  const [joined, setJoined] = useState(false)
  const preview = useQuery({
    queryKey: ['invitation', token],
    queryFn: () => previewInvitation(token),
    // Accepting it ends it: asking again would say it is not valid.
    staleTime: Infinity,
  })
  if (!preview.data) return <Unread error={preview.error} retry={() => void preview.refetch()} />
  const to: InvitationPreview = preview.data
  return (
    <Welcome to={to}>
      {joined ? (
        <>
          <p role="status">You are in the server. Sign in as {to.email} to open it.</p>
          <SignIn next={serverPath('/', to.slug)} />
        </>
      ) : (
        <AcceptForm
          token={token}
          preview={to}
          onDone={() => {
            // Whoever has an account and is signed in goes on with it.
            if (signedIn && !to.password_required) return arrive(to.slug)
            forgetInvite()
            greet(to.slug, 'joined')
            setJoined(true)
          }}
        />
      )}
    </Welcome>
  )
}
