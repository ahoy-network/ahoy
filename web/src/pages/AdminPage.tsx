import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { deleteOwnerless, fetchOwnerless, transferOwnerless, type OwnerlessRoom } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { nameOf, roomKeys } from '@/lib/rooms'

export function AdminPage() {
  const { me, can } = useAuth()
  return (
    <div className="max-w-3xl space-y-6">
      <h1 className="text-2xl font-semibold">Admin</h1>
      {can(Permission.RoomAdmin) ? (
        <Ownerless />
      ) : (
        <p className="text-muted-foreground">Nothing to administer in {me?.tenant.name} with your role.</p>
      )}
    </div>
  )
}

function Ownerless() {
  const rooms = useQuery({ queryKey: roomKeys.ownerless, queryFn: fetchOwnerless })
  return (
    <section className="space-y-4">
      <div className="space-y-1">
        <h2 className="text-lg font-semibold">Rooms without an owner</h2>
        <p className="text-sm text-muted-foreground">
          Their owner left the team. Give each one to someone in it, or delete it. You cannot read what is said there, and
          what you do is recorded.
        </p>
      </div>
      {rooms.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {rooms.isError && (
        <div className="space-y-3">
          <FormError error={rooms.error} />
          <Button variant="outline" onClick={() => void rooms.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {rooms.data?.length === 0 && <p className="text-muted-foreground">Every room has its owner.</p>}
      {!!rooms.data?.length && (
        <ul aria-label="Rooms without an owner" className="divide-y rounded-xl border">
          {rooms.data.map((r) => (
            <li key={r.id} className="space-y-3 px-4 py-3">
              <Row room={r} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function Row({ room }: { room: OwnerlessRoom }) {
  const client = useQueryClient()
  const [next, setNext] = useState('')
  const onSuccess = () => client.invalidateQueries({ queryKey: ['rooms'] })
  const transfer = useMutation({ mutationFn: () => transferOwnerless(room.id, next), onSuccess })
  const remove = useMutation({ mutationFn: () => deleteOwnerless(room.id), onSuccess })
  const busy = transfer.isPending || remove.isPending
  const heir = room.people.find((p) => p.id === next)

  return (
    <>
      <div>
        <p className="flex flex-wrap items-center gap-2 font-medium">
          {room.name} <span className="font-normal text-muted-foreground">#{room.slug}</span>
          <Badge variant="outline">{room.visibility === 'private' ? 'Private' : 'Visible to the team'}</Badge>
        </p>
        <p className="text-sm text-muted-foreground">It was {nameOf(room.owner)}’s.</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {room.people.length > 0 ? (
          <Select
            aria-label={`New owner of ${room.name}`}
            value={next}
            disabled={busy}
            onChange={(e) => setNext(e.target.value)}
          >
            <option value="">Choose a new owner…</option>
            {room.people.map((p) => (
              <option key={p.id} value={p.id}>
                {nameOf(p)} (@{p.handle})
              </option>
            ))}
          </Select>
        ) : (
          <p className="text-sm text-muted-foreground">Nobody of the team is left in it.</p>
        )}
        {heir && (
          <ConfirmButton
            key={heir.id}
            label="Make owner"
            question={`Hand the room over to ${nameOf(heir)}?`}
            disabled={busy}
            onConfirm={() => transfer.mutate()}
          />
        )}
        <ConfirmButton
          label="Delete room"
          question="Delete it for everyone? This cannot be undone."
          disabled={busy}
          onConfirm={() => remove.mutate()}
        />
      </div>
      <FormError error={transfer.error ?? remove.error} />
    </>
  )
}
