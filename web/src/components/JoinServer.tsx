import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ServerLogo } from '@/components/Avatar'
import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { answerReceived, type ReceivedInvitation } from '@/lib/api'
import { greet } from '@/lib/hello'
import { receivedKey, useReceived } from '@/lib/invitations'
import { inviteIn, inviteUrl } from '@/lib/invite'
import { load, visit } from '@/lib/server'

/** The servers that invited the caller, to join or to refuse. */
export function Received() {
  const received = useReceived().data ?? []
  if (received.length === 0) return null
  return (
    <section aria-label="You are invited" className="space-y-2">
      <h3 className="text-sm font-medium">You are invited</h3>
      <ul className="space-y-3">
        {received.map((i) => (
          <Entry key={i.id} invitation={i} />
        ))}
      </ul>
    </section>
  )
}

function Entry({ invitation: i }: { invitation: ReceivedInvitation }) {
  const client = useQueryClient()
  const answer = useMutation({
    mutationFn: (accept: boolean) => answerReceived(i.id, accept),
    onSuccess: (server, accepted) => {
      if (!accepted) return client.invalidateQueries({ queryKey: receivedKey })
      greet(server.slug, 'joined')
      visit(server.slug)
    },
  })
  const busy = answer.isPending || answer.isSuccess
  return (
    <li aria-label={i.team} className="space-y-2">
      <div className="flex flex-wrap items-center gap-2.5">
        <ServerLogo name={i.team} src={i.logo} size={32} />
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium">{i.team}</p>
          {i.inviter && <p className="truncate text-[13px] text-muted-foreground">{i.inviter} invites you</p>}
        </div>
        <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => answer.mutate(false)}>
          Decline
        </Button>
        <Button type="button" size="sm" disabled={busy} onClick={() => answer.mutate(true)}>
          Join
        </Button>
      </div>
      <FormError error={answer.error} />
    </li>
  )
}

/** Opens the invitation in a link that someone was given. */
export function JoinWithLink() {
  const [link, setLink] = useState('')
  const [wrong, setWrong] = useState(false)
  return (
    <form
      aria-label="Join with a link"
      onSubmit={(e) => {
        e.preventDefault()
        const invite = inviteIn(link.trim())
        if (!invite) return setWrong(true)
        load(inviteUrl(invite).slice(window.location.origin.length))
      }}
    >
      <Field label="Join with a link">
        {(p) => (
          <div className="flex gap-2">
            <Input
              {...p}
              required
              autoComplete="off"
              placeholder={`${window.location.origin}/invite#…`}
              value={link}
              onChange={(e) => {
                setLink(e.target.value)
                setWrong(false)
              }}
            />
            <Button type="submit" variant="outline" disabled={!link.trim()}>
              Continue
            </Button>
          </div>
        )}
      </Field>
      {wrong && (
        <p role="alert" className="mt-1.5 text-sm text-destructive">
          This is not an invitation link. Copy all of it and try again.
        </p>
      )}
    </form>
  )
}
