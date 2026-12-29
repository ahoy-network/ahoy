import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'

import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { acceptInvitation, type InvitationPreview } from '@/lib/api'

/** Joins with an invitation to an email, creating the account when there is none. */
export function AcceptForm({
  token,
  preview: { team, email, password_required: creates },
  onDone,
}: {
  token: string
  preview: InvitationPreview
  onDone: () => void
}) {
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const accept = useMutation({ mutationFn: () => acceptInvitation({ token, name, password }), onSuccess: onDone })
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
