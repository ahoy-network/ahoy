import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { RoomForm } from '@/components/RoomForm'
import { RoomMembers } from '@/components/RoomMembers'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ApiError, deleteRoom, fetchRoom, joinRoom, leaveRoom, updateRoom, type Room } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { roomKeys } from '@/lib/rooms'

export function RoomPage() {
  const { id = '' } = useParams()
  const room = useQuery({ queryKey: roomKeys.detail(id), queryFn: () => fetchRoom(id) })

  if (room.isPending) {
    return (
      <p role="status" className="text-muted-foreground">
        Loading…
      </p>
    )
  }
  if (room.isError) {
    const missing = room.error instanceof ApiError && room.error.status === 404
    return (
      <div className="space-y-3">
        <p role="alert">
          {missing ? 'This room does not exist, or you don’t have access to it.' : room.error.message}
        </p>
        {missing ? (
          <Button asChild variant="outline">
            <Link to="/rooms">See your rooms</Link>
          </Button>
        ) : (
          <Button variant="outline" onClick={() => void room.refetch()}>
            Try again
          </Button>
        )}
      </div>
    )
  }
  return <RoomView key={id} room={room.data} />
}

function RoomView({ room }: { room: Room }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const canManage = can(Permission.RoomWrite) && room.actions.includes('manage')
  const canDelete = can(Permission.RoomWrite) && room.actions.includes('delete')

  const refresh = () => client.invalidateQueries({ queryKey: ['rooms'] })
  const goBack = async () => {
    await navigate('/rooms')
    client.removeQueries({ queryKey: roomKeys.detail(room.id) })
    void client.invalidateQueries({ queryKey: roomKeys.lists })
  }
  const update = useMutation({
    mutationFn: (settings: Parameters<typeof updateRoom>[1]) => updateRoom(room.id, settings),
    onSuccess: async () => {
      await refresh()
      setEditing(false)
    },
  })
  const join = useMutation({ mutationFn: () => joinRoom(room.id), onSuccess: refresh })
  const leave = useMutation({ mutationFn: () => leaveRoom(room.id), onSuccess: goBack })
  const remove = useMutation({ mutationFn: () => deleteRoom(room.id), onSuccess: goBack })

  return (
    <div className="max-w-3xl space-y-8">
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-2xl font-semibold">{room.name}</h1>
          <span className="text-muted-foreground">#{room.slug}</span>
          <Badge variant="outline">{room.visibility === 'private' ? 'Private' : 'Visible to the team'}</Badge>
          {room.role && <Badge variant="secondary">You: {room.role}</Badge>}
        </div>
        {room.topic && <p className="text-muted-foreground">{room.topic}</p>}
        <div className="flex flex-wrap items-center gap-2">
          {!room.role && room.join_policy === 'open' && (
            <Button size="sm" disabled={join.isPending} onClick={() => join.mutate()}>
              Join room
            </Button>
          )}
          {!room.role && room.join_policy === 'invite' && (
            <p className="text-sm text-muted-foreground">To get in, ask its owner or an admin to add you.</p>
          )}
          {canManage && !editing && (
            <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
              Edit settings
            </Button>
          )}
          {room.role && room.role !== 'owner' && (
            <ConfirmButton
              label="Leave room"
              question="Leave, along with your agents?"
              disabled={leave.isPending}
              onConfirm={() => leave.mutate()}
            />
          )}
          {canDelete && (
            <ConfirmButton
              label="Delete room"
              question="Delete it for everyone? This cannot be undone."
              disabled={remove.isPending}
              onConfirm={() => remove.mutate()}
            />
          )}
        </div>
        <FormError error={join.error ?? leave.error ?? remove.error} />
      </div>
      {editing && (
        <RoomForm
          initial={{
            slug: room.slug,
            name: room.name,
            topic: room.topic,
            visibility: room.visibility,
            join_policy: room.join_policy,
          }}
          submitLabel="Save"
          pending={update.isPending}
          error={update.error}
          onSubmit={(settings) => update.mutate(settings)}
          onCancel={() => {
            setEditing(false)
            update.reset()
          }}
        />
      )}
      <RoomMembers room={room} />
    </div>
  )
}
