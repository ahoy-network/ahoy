import { useMutation, useQueryClient } from '@tanstack/react-query'
import { UserPlus } from 'lucide-react'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Segmented } from '@/components/ui/segmented'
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
import { LINK_DAYS } from '@/lib/invitations'
import { inviteUrl } from '@/lib/invite'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { roleName, roomKeys, ROOM_ROLES } from '@/lib/rooms'

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

const DELIVERY: Record<NonNullable<IssuedInvitation['delivery']>, string> = {
  sent: 'The email is on its way. You can also share this link with them.',
  failed: 'The email could not be sent. Share this link with them.',
  skipped: 'No email is sent from here. Share this link with them.',
  pending: 'They already had an invitation to the server, and it still works. They will enter this channel as well.',
}

/** The invitations of a room, for whoever manages it. */
export function RoomInvitations({ room }: { room: Room }) {
  const client = useQueryClient()
  const key = roomKeys.invitations(room.id)
  const open = usePaged(key, (offset) => fetchInvitations(room.id, offset))
  const [inviting, setInviting] = useState(false)
  const refresh = () => client.invalidateQueries({ queryKey: key })

  return (
    <Section
      title="Invitations"
      about="For someone who is not here yet, or not even in the server."
      actions={
        <Button size="sm" variant="outline" onClick={() => setInviting(true)}>
          <UserPlus aria-hidden /> Invite…
        </Button>
      }
    >
      <PagedList query={open} label="Invitations" empty="No open invitations.">
        {(i) => <Row room={room} invitation={i} onRevoked={refresh} />}
      </PagedList>
      {inviting && <InviteToRoom room={room} onMade={() => void refresh()} onClose={() => setInviting(false)} />}
    </Section>
  )
}

function InviteToRoom({ room, onMade, onClose }: { room: Room; onMade: () => void; onClose: () => void }) {
  const mayEmail = useAuth().can(Permission.PeopleInvite)
  const [way, setWay] = useState<'email' | 'link'>(mayEmail ? 'email' : 'link')
  return (
    <Dialog title={`Invite to #${room.slug}`} onClose={onClose}>
      {mayEmail && (
        <Segmented
          label="How to invite"
          value={way}
          options={[
            { value: 'email', label: 'By email' },
            { value: 'link', label: 'With a link' },
          ]}
          onChange={setWay}
        />
      )}
      {way === 'email' ? <EmailForm room={room} onMade={onMade} /> : <LinkForm room={room} onMade={onMade} />}
    </Dialog>
  )
}

function RoleField({ value, onChange }: { value: RoomRole; onChange: (role: RoomRole) => void }) {
  return (
    <Field label="Role">
      {(p) => <Select {...p} className="w-full" value={value} options={ROOM_ROLES} onChange={onChange} />}
    </Field>
  )
}

function LinkForm({ room, onMade }: { room: Room; onMade: () => void }) {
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
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        make.mutate()
      }}
    >
      <p className="text-muted-foreground">It only works for people who are already in the server.</p>
      <RoleField value={role} onChange={setRole} />
      <div className="grid grid-cols-2 gap-3">
        <Field label="Works for">
          {(p) => <Select {...p} className="w-full" value={days} options={LINK_DAYS} onChange={setDays} />}
        </Field>
        <Field label="People who can use it">
          {(p) => (
            <Input {...p} type="number" min={1} max={1000} placeholder="No limit" value={uses} onChange={(e) => setUses(e.target.value)} />
          )}
        </Field>
      </div>
      <FormError error={make.error} />
      {make.data && <Made key={make.data.id} invitation={make.data} />}
      <div className="flex justify-end">
        <Button type="submit" variant={make.data ? 'outline' : 'default'} disabled={make.isPending}>
          {make.data ? 'Create another link' : 'Create link'}
        </Button>
      </div>
    </form>
  )
}

function EmailForm({ room, onMade }: { room: Room; onMade: () => void }) {
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<RoomRole>('member')
  const invite = useMutation({
    mutationFn: () => inviteByEmail(room.id, { email, role }),
    onSuccess: () => {
      setEmail('')
      onMade()
    },
  })
  return (
    <form
      aria-label="Invite by email"
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        invite.mutate()
      }}
    >
      <Field label="Email" hint="They join the server as a member, and enter this channel.">
        {(p) => <Input {...p} type="email" required autoFocus value={email} onChange={(e) => setEmail(e.target.value)} />}
      </Field>
      <RoleField value={role} onChange={setRole} />
      <FormError error={invite.error} />
      {invite.data && <Made key={invite.data.id} invitation={invite.data} />}
      <div className="flex justify-end">
        <Button type="submit" disabled={invite.isPending}>
          Invite
        </Button>
      </div>
    </form>
  )
}

function Made({ invitation: { kind, token, email, delivery } }: { invitation: IssuedInvitation }) {
  const url = token && inviteUrl({ kind, token })
  return (
    <div role="status" className="space-y-2 rounded-lg border bg-muted p-4 text-sm">
      <p>
        {email && <strong>{email}: </strong>}
        {delivery ? DELIVERY[delivery] : 'The link is ready.'} {url && 'Copy it now: it is not shown again.'}
      </p>
      {url && <CopyLink url={url} />}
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
          {roleName(i.role)} · {i.kind === 'link' && `${uses} · `}by @{i.invited_by} ·{' '}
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
