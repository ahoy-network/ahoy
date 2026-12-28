import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import {
  fetchInvitations,
  inviteByEmail,
  inviteByLink,
  revokeInvitation,
  type Invitation,
  type IssuedInvitation,
  type Room,
  type RoomRole,
} from '@/lib/api'
import { inviteUrl } from '@/lib/invite'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { roomKeys } from '@/lib/rooms'

const ROLES: RoomRole[] = ['admin', 'member', 'observer']
const DAYS = [1, 7, 30]
const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

const DELIVERY: Record<NonNullable<IssuedInvitation['delivery']>, string> = {
  sent: 'The email is on its way. You can also share this link with them.',
  failed: 'The email could not be sent. Share this link with them.',
  skipped: 'No email is sent from here. Share this link with them.',
  pending: 'They already had an invitation to the server, and it still works. They will enter this channel as well.',
}

/** The invitations of a room, for whoever manages it. */
export function RoomInvitations({ room }: { room: Room }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const key = roomKeys.invitations(room.id)
  const open = usePaged(key, (offset) => fetchInvitations(room.id, offset))
  const [made, setMade] = useState<IssuedInvitation | null>(null)
  const refresh = () => client.invalidateQueries({ queryKey: key })
  const onMade = (invitation: IssuedInvitation) => {
    setMade(invitation)
    void refresh()
  }

  return (
    <section className="space-y-4">
      <h2 className="font-semibold">Invitations</h2>
      <LinkForm room={room} onMade={onMade} />
      {can(Permission.PeopleInvite) && <EmailForm room={room} onMade={onMade} />}
      {made && <Made key={made.id} invitation={made} />}
      <PagedList query={open} label="Invitations" empty="No open invitations.">
        {(i) => (
          <Row
            room={room}
            invitation={i}
            onRevoked={() => {
              setMade((m) => (m?.id === i.id ? null : m))
              return refresh()
            }}
          />
        )}
      </PagedList>
    </section>
  )
}

function RoleField({ value, onChange }: { value: RoomRole; onChange: (role: RoomRole) => void }) {
  return (
    <Field label="Role">
      {(p) => (
        <Select {...p} className="block" value={value} onChange={(e) => onChange(e.target.value as RoomRole)}>
          {ROLES.map((r) => (
            <option key={r}>{r}</option>
          ))}
        </Select>
      )}
    </Field>
  )
}

function LinkForm({ room, onMade }: { room: Room; onMade: (i: IssuedInvitation) => void }) {
  const [role, setRole] = useState<RoomRole>('member')
  const [days, setDays] = useState(7)
  const [uses, setUses] = useState('')
  const make = useMutation({
    mutationFn: () => inviteByLink(room.id, { role, days, max_uses: Number(uses) }),
    onSuccess: onMade,
  })
  return (
    <form
      aria-label="Invite with a link"
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        make.mutate()
      }}
    >
      <p className="text-sm text-muted-foreground">A link lets people of the server in, and nobody else.</p>
      <div className="flex flex-wrap items-end gap-2">
        <RoleField value={role} onChange={setRole} />
        <Field label="Works for">
          {(p) => (
            <Select {...p} className="block" value={days} onChange={(e) => setDays(Number(e.target.value))}>
              {DAYS.map((d) => (
                <option key={d} value={d}>
                  {d === 1 ? '1 day' : `${d} days`}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label="Uses">
          {(p) => (
            <Input
              {...p}
              type="number"
              min={1}
              max={1000}
              placeholder="Any"
              className="block w-24"
              value={uses}
              onChange={(e) => setUses(e.target.value)}
            />
          )}
        </Field>
        <Button type="submit" variant="outline" disabled={make.isPending}>
          Create link
        </Button>
      </div>
      <FormError error={make.error} />
    </form>
  )
}

function EmailForm({ room, onMade }: { room: Room; onMade: (i: IssuedInvitation) => void }) {
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<RoomRole>('member')
  const invite = useMutation({
    mutationFn: () => inviteByEmail(room.id, { email, role }),
    onSuccess: (made) => {
      setEmail('')
      onMade(made)
    },
  })
  return (
    <form
      aria-label="Invite someone new"
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        invite.mutate()
      }}
    >
      <p className="text-sm text-muted-foreground">
        Someone who is not in the server joins it as a member, and enters this channel.
      </p>
      <div className="flex flex-wrap items-end gap-2">
        <Field label="Email">
          {(p) => (
            <Input
              {...p}
              type="email"
              required
              className="block w-64"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
          )}
        </Field>
        <RoleField value={role} onChange={setRole} />
        <Button type="submit" variant="outline" disabled={invite.isPending}>
          Invite
        </Button>
      </div>
      <FormError error={invite.error} />
    </form>
  )
}

function Made({ invitation: { kind, token, email, delivery } }: { invitation: IssuedInvitation }) {
  const [copied, setCopied] = useState<boolean | null>(null)
  const url = token && inviteUrl({ kind, token })
  return (
    <div role="status" className="space-y-2 rounded-lg border bg-muted p-4 text-sm">
      <p>
        {email && <strong>{email}: </strong>}
        {delivery ? DELIVERY[delivery] : 'The link is ready.'} {url && 'Copy it now: it is not shown again.'}
      </p>
      {url && (
        <div className="flex gap-2">
          <Input readOnly aria-label="Invitation link" value={url} onFocus={(e) => e.target.select()} />
          <Button
            variant="outline"
            onClick={() => {
              // Without HTTPS the browser offers no clipboard.
              void Promise.resolve(navigator.clipboard?.writeText(url).then(() => true) ?? false)
                .catch(() => false)
                .then(setCopied)
            }}
          >
            {copied ? 'Copied' : 'Copy'}
          </Button>
        </div>
      )}
      {copied === false && <p>Your browser did not allow it: select the link and copy it.</p>}
    </div>
  )
}

function Row({
  room,
  invitation: i,
  onRevoked,
}: {
  room: Room
  invitation: Invitation
  onRevoked: () => Promise<void>
}) {
  const revoke = useMutation({ mutationFn: () => revokeInvitation(room.id, i.id), onSuccess: onRevoked })
  const uses = i.max_uses ? `${i.uses} of ${i.max_uses} uses` : i.uses === 1 ? '1 use' : `${i.uses} uses`
  return (
    <>
      <div className="min-w-0">
        <p className="truncate font-medium">{i.email ?? 'Link'}</p>
        <p className="text-sm text-muted-foreground">
          {i.role} · {i.kind === 'link' && `${uses} · `}by @{i.invited_by} ·{' '}
          {i.kind === 'link' ? 'until' : 'to accept by'}{' '}
          <time dateTime={i.expires_at}>{day.format(new Date(i.expires_at))}</time>
        </p>
      </div>
      <ConfirmButton
        label="Revoke"
        question={i.email ? `Revoke the invitation of ${i.email}?` : 'Revoke this link?'}
        disabled={revoke.isPending}
        onConfirm={() => revoke.mutate()}
      />
      <FormError error={revoke.error} />
    </>
  )
}
