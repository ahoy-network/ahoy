import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link2 } from 'lucide-react'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { MadeInvitation } from '@/components/MadeInvitation'
import { PagedList } from '@/components/PagedList'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import {
  fetchInvitations,
  inviteByLink,
  renewRoomInvitation,
  revokeInvitation,
  type Invitation,
  type Room,
  type RoomRole,
} from '@/lib/api'
import { LINK_DAYS } from '@/lib/invitations'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { roleName, roomKeys, ROOM_ROLES } from '@/lib/rooms'

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

/** The invitations of a room, for whoever manages it. */
export function RoomInvitations({ room }: { room: Room }) {
  const client = useQueryClient()
  const key = roomKeys.invitations(room.id)
  const open = usePaged(key, (offset) => fetchInvitations(room.id, offset))
  const [linking, setLinking] = useState(false)
  const refresh = () => client.invalidateQueries({ queryKey: key })

  return (
    <Section
      title="Invitations"
      about="Whoever accepts one by email also joins the server, as a member or as a guest. A link only works for people who are already in it."
      actions={
        <Button size="sm" variant="outline" onClick={() => setLinking(true)}>
          <Link2 aria-hidden /> Create link…
        </Button>
      }
    >
      <PagedList query={open} label="Invitations" empty="No open invitations.">
        {(i) => <Row room={room} invitation={i} onChanged={refresh} />}
      </PagedList>
      {linking && (
        <Dialog title={`Link to #${room.slug}`} onClose={() => setLinking(false)}>
          <LinkForm room={room} onMade={() => void refresh()} />
        </Dialog>
      )}
    </Section>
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
      <p className="text-muted-foreground">It only works for the members of the server, not for guests.</p>
      <Field label="Role">
        {(p) => <Select {...p} className="w-full" value={role} options={ROOM_ROLES} onChange={setRole} />}
      </Field>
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
      {make.data && <MadeInvitation key={make.data.id} invitation={make.data} />}
      <div className="flex justify-end">
        <Button type="submit" variant={make.data ? 'outline' : 'default'} disabled={make.isPending}>
          {make.data ? 'Create another link' : 'Create link'}
        </Button>
      </div>
    </form>
  )
}

function Row({
  room,
  invitation: i,
  onChanged,
}: {
  room: Room
  invitation: Invitation
  onChanged: () => Promise<void>
}) {
  const mayInvite = useAuth().can(Permission.PeopleInvite)
  const renew = useMutation({ mutationFn: () => renewRoomInvitation(room.id, i.id), onSuccess: onChanged })
  const revoke = useMutation({ mutationFn: () => revokeInvitation(room.id, i.id), onSuccess: onChanged })
  const uses = i.max_uses ? `${i.uses} of ${i.max_uses} uses` : i.uses === 1 ? '1 use' : `${i.uses} uses`
  return (
    <>
      <div className="min-w-0">
        <p className="truncate font-medium">{i.email ?? 'Link'}</p>
        <p className="text-[13px] text-muted-foreground">
          {i.guest && 'Guest · '}
          {roleName(i.role)} · {i.kind === 'link' && `${uses} · `}by @{i.invited_by} ·{' '}
          {i.kind === 'link' ? 'until' : 'to accept by'}{' '}
          <time dateTime={i.expires_at}>{day.format(new Date(i.expires_at))}</time>
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {i.kind === 'email' && mayInvite && (
          <Button
            variant="outline"
            size="sm"
            aria-label={`New link for ${i.email}`}
            disabled={renew.isPending}
            onClick={() => renew.mutate()}
          >
            New link
          </Button>
        )}
        <ConfirmButton
          label="Revoke"
          question={i.email ? `Revoke the invitation of ${i.email}?` : 'Revoke this link?'}
          disabled={revoke.isPending}
          onConfirm={() => revoke.mutate()}
        />
      </div>
      {renew.data && (
        <div className="basis-full space-y-2">
          <MadeInvitation key={renew.data.token} invitation={renew.data} named={false} />
          <p className="text-[13px] text-muted-foreground">The earlier link no longer works.</p>
        </div>
      )}
      <FormError error={revoke.error ?? renew.error} />
    </>
  )
}
