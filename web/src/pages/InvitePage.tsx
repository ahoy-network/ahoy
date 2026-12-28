import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { WelcomePage } from '@/components/WelcomePage'
import { acceptInvitation, ApiError, loginUrl, previewInvitation, redeemInvitation } from '@/lib/api'
import { forgetInvite, keepInvite, readInvite, type Invite } from '@/lib/invite'
import { pathOf } from '@/lib/rooms'

/** Where an invitation leads: into the team, when it is by email, and into the room. */
export function InvitePage() {
  const auth = useAuth()
  const { hash } = useLocation()
  const invite = readInvite(hash)

  useEffect(() => {
    const given = readInvite(hash)
    if (given) keepInvite(given)
  }, [hash])

  return (
    <WelcomePage title="You’re invited to Ahoy">
      {!invite ? (
        <>
          <p role="alert">This link is incomplete. Ask for the whole link and open it again.</p>
          <Button asChild variant="outline" className="w-full">
            <Link to="/">Go to Ahoy</Link>
          </Button>
        </>
      ) : auth.status === 'loading' ? (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      ) : auth.status === 'error' ? (
        <>
          <FormError error={auth.error} />
          <Button variant="outline" className="w-full" onClick={auth.retry}>
            Try again
          </Button>
        </>
      ) : auth.status === 'authenticated' ? (
        <Enter key={invite.token} invite={invite} />
      ) : invite.kind === 'email' ? ( // whoever has an account keeps it
        <Accept key={invite.token} token={invite.token} />
      ) : (
        <>
          <p className="text-sm text-muted-foreground">This link is for people of the server. Sign in to enter the channel.</p>
          {auth.status === 'outside' ? <OtherAccount /> : <SignIn />}
        </>
      )}
    </WelcomePage>
  )
}

function SignIn() {
  return (
    <Button asChild className="w-full" size="lg">
      <a href={loginUrl('/invite')}>Sign in</a>
    </Button>
  )
}

function OtherAccount() {
  const { logout } = useAuth()
  const signOut = useMutation({ mutationFn: logout })
  return (
    <>
      <p className="text-sm text-muted-foreground">The account you are using is not in this server.</p>
      <Button variant="outline" className="w-full" disabled={signOut.isPending} onClick={() => signOut.mutate()}>
        Sign out
      </Button>
      <FormError error={signOut.error} />
    </>
  )
}

function Enter({ invite }: { invite: Invite }) {
  const { me, logout } = useAuth()
  const client = useQueryClient()
  const navigate = useNavigate()
  const enter = useMutation({
    mutationFn: () => redeemInvitation(invite.token),
    onSuccess: async (room) => {
      forgetInvite()
      void client.invalidateQueries({ queryKey: ['rooms'] })
      await navigate(pathOf(room), { replace: true })
    },
  })
  const signOut = useMutation({ mutationFn: logout })

  return (
    <>
      <p className="text-sm text-muted-foreground">
        You are signed in to {me?.tenant.name} as {me?.user.email}.
      </p>
      <Button className="w-full" size="lg" disabled={enter.isPending} onClick={() => enter.mutate()}>
        Enter the channel
      </Button>
      <FormError error={enter.error ?? signOut.error} />
      {enter.isError && invite.kind === 'email' && (
        <>
          <p className="text-sm text-muted-foreground">
            If it was sent to another address, sign out and open the link again.
          </p>
          <Button variant="outline" className="w-full" disabled={signOut.isPending} onClick={() => signOut.mutate()}>
            Sign out
          </Button>
        </>
      )}
    </>
  )
}

function Accept({ token }: { token: string }) {
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const preview = useQuery({
    queryKey: ['invitation', token],
    queryFn: () => previewInvitation(token),
    // Accepting it ends it: asking again would say it is not valid.
    staleTime: Infinity,
  })
  const accept = useMutation({ mutationFn: () => acceptInvitation({ token, name, password }) })

  if (accept.isSuccess) {
    return (
      <>
        <p role="status">You are in the server. Sign in to enter the channel.</p>
        <SignIn />
      </>
    )
  }
  if (preview.isPending) {
    return (
      <p role="status" className="text-muted-foreground">
        Loading…
      </p>
    )
  }
  if (preview.isError) {
    const invalid = preview.error instanceof ApiError && preview.error.status === 404
    return (
      <>
        <FormError error={preview.error} />
        {invalid ? (
          <>
            <p className="text-sm text-muted-foreground">If you already accepted it, sign in.</p>
            <SignIn />
          </>
        ) : (
          <Button variant="outline" className="w-full" onClick={() => void preview.refetch()}>
            Try again
          </Button>
        )}
      </>
    )
  }

  const { team, email, password_required: creates } = preview.data
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        accept.mutate()
      }}
    >
      <p className="text-sm text-muted-foreground">
        Join {team} as {email}.{!creates && ' You keep the account you already have.'}
      </p>
      {creates && (
        <>
          <Field label="Your name">
            {(p) => (
              <Input
                {...p}
                required
                maxLength={100}
                autoComplete="name"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            )}
          </Field>
          <Field label="Password" hint="You will sign in with it.">
            {(p) => (
              <Input
                {...p}
                required
                type="password"
                autoComplete="new-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            )}
          </Field>
        </>
      )}
      <Button type="submit" className="w-full" size="lg" disabled={accept.isPending}>
        Join the server
      </Button>
      <FormError error={accept.error} />
    </form>
  )
}
