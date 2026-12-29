import { CopyLink } from '@/components/CopyLink'
import type { IssuedInvitation } from '@/lib/api'
import { inviteUrl } from '@/lib/invite'

const DELIVERY: Record<NonNullable<IssuedInvitation['delivery']>, string> = {
  sent: 'The email is on its way. You can also send them this link.',
  failed: 'The email could not be sent. Send them this link.',
  skipped: 'Ahoy did not send an email. Send them this link.',
  pending: 'They already had an invitation to the server, and it still works. They will enter this channel as well.',
}

/** An invitation to a channel just made or renewed, with its link, which is not shown again. */
export function MadeInvitation({
  invitation: { kind, token, email, delivery },
  named = true,
}: {
  invitation: IssuedInvitation
  /** Says whose it is, where nothing else does. */
  named?: boolean
}) {
  const url = token && inviteUrl({ kind, token })
  return (
    <div role="status" className="space-y-2">
      {named && email && <p className="font-medium break-all">{email}</p>}
      <p className="text-[13px] text-muted-foreground">
        {delivery ? DELIVERY[delivery] : 'The link is ready.'} {url && 'Copy it now: it is not shown again.'}
        {url && email && ' It only works for this address.'}
      </p>
      {url && <CopyLink url={url} label={email ? `Link for ${email}` : undefined} />}
    </div>
  )
}
