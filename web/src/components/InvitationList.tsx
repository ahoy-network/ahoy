import { useMutation } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { CopyLink } from '@/components/CopyLink'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { renewInvitation, withdrawInvitation, type ServerInvitation } from '@/lib/api'
import { deliveryText, linkOf, useRefreshInvitations } from '@/lib/invitations'
import { ROLE, useMembers } from '@/lib/servers'

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

/** Invitations to the server, each with what can still be done about it. */
export function InvitationList({ items, label }: { items: ServerInvitation[]; label: string }) {
  return (
    <ul aria-label={label} className="divide-y rounded-lg border">
      {items.map((i) => (
        <Entry key={i.id} invitation={i} />
      ))}
    </ul>
  )
}

function about(i: ServerInvitation): string {
  if (i.state === 'proposed') return 'Waits for an administrator'
  if (i.state === 'declined') return 'An administrator declined it'
  const until = i.expires_at ? ` · until ${day.format(new Date(i.expires_at))}` : ''
  return (i.kind === 'link' ? `${i.uses} of ${i.max_uses} used` : ROLE[i.role]) + until
}

function Entry({ invitation: i }: { invitation: ServerInvitation }) {
  const { me } = useAuth()
  const by = useMembers().data?.find((m) => m.user_id === i.invited_by)?.name
  const refresh = useRefreshInvitations()
  const withdraw = useMutation({ mutationFn: () => withdrawInvitation(i.id), onSuccess: refresh })
  const renew = useMutation({ mutationFn: () => renewInvitation(i.id), onSuccess: refresh })
  const again = renew.data && linkOf(renew.data)
  return (
    <li aria-label={i.email ?? 'Link'} className="space-y-2 px-4 py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-52">
          <p className="truncate font-medium">{i.email ?? 'Link'}</p>
          <p className="text-[13px] text-muted-foreground">
            {about(i)}
            {by && i.invited_by !== me?.user.id && ` · by ${by}`}
          </p>
        </div>
        {i.kind === 'email' && i.state === 'open' && (
          <Button variant="outline" size="sm" disabled={renew.isPending} onClick={() => renew.mutate()}>
            New link
          </Button>
        )}
        {i.state !== 'declined' && (
          <ConfirmButton
            label="Revoke"
            question={i.email ? `Revoke the invitation of ${i.email}?` : 'Revoke this link?'}
            disabled={withdraw.isPending}
            onConfirm={() => withdraw.mutate()}
          />
        )}
      </div>
      {renew.data && again && (
        <div role="status" className="space-y-2 text-sm">
          <p>{deliveryText(renew.data)} The earlier link no longer works.</p>
          <CopyLink key={again} url={again} label={`Link for ${i.email}`} />
        </div>
      )}
      <FormError error={withdraw.error ?? renew.error} />
    </li>
  )
}
