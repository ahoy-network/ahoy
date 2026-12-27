import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ContextLink } from '@/components/context/ContextLink'
import { ContextView } from '@/components/context/ContextView'
import { ConversationView } from '@/components/conversation/ConversationView'
import { FormError } from '@/components/Field'
import { RoomForm } from '@/components/RoomForm'
import { RoomInvitations } from '@/components/RoomInvitations'
import { RoomMembers } from '@/components/RoomMembers'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ApiError, deleteRoom, fetchRoom, joinRoom, leaveRoom, updateRoom, type Room } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { pathOf, roomKeys } from '@/lib/rooms'

/** The conversation of a room or a direct message; for someone outside, how to get in. */
export function RoomPage() {
  return (
    <WithRoom>
      {(room) =>
        room.role ? (
          <ConversationView key={room.id} room={room} />
        ) : (
          <div className="p-8">
            <RoomDetails key={room.id} room={room} />
          </div>
        )
      }
    </WithRoom>
  )
}

export function RoomDetailsPage() {
  return (
    <WithRoom>
      {(room) =>
        room.kind === 'dm' ? (
          <Navigate to={pathOf(room)} replace />
        ) : (
          <div className="p-8">
            <RoomDetails key={room.id} room={room} />
          </div>
        )
      }
    </WithRoom>
  )
}

/** What everyone in a room has to know, kept apart from the conversation. */
export function RoomContextPage() {
  return (
    <WithRoom>
      {(room) =>
        room.kind === 'dm' || !room.role ? (
          <Navigate to={pathOf(room)} replace />
        ) : (
          <div className="p-8">
            <ContextView
              of={{ kind: 'rooms', id: room.id }}
              missing="This room does not exist, or you don’t have access to it."
              heading={() => (
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <h1 className="text-2xl font-semibold">Context of #{room.slug}</h1>
                  <Button asChild variant="outline" size="sm">
                    <Link to={pathOf(room)}>Open conversation</Link>
                  </Button>
                </div>
              )}
            />
          </div>
        )
      }
    </WithRoom>
  )
}

function WithRoom({ children }: { children: (room: Room) => React.ReactNode }) {
  const { id = '' } = useParams()
  const room = useQuery({ queryKey: roomKeys.detail(id), queryFn: () => fetchRoom(id) })
  const missing = room.error instanceof ApiError && room.error.status === 404

  // A room already on screen stays there while the server cannot be reached.
  if (room.data && !missing) return children(room.data)
  if (room.isPending) {
    return (
      <p role="status" className="p-8 text-muted-foreground">
        Loading…
      </p>
    )
  }
  return (
    <div className="space-y-3 p-8">
      <p role="alert">
        {missing ? 'This room does not exist, or you don’t have access to it.' : room.error?.message}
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

function RoomDetails({ room }: { room: Room }) {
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
  const pause = useMutation({
    mutationFn: () => updateRoom(room.id, { agents_paused: !room.agents_paused }),
    onSuccess: refresh,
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
          {room.agents_paused && <Badge variant="outline">Agents paused</Badge>}
        </div>
        {room.topic && <p className="text-muted-foreground">{room.topic}</p>}
        <div className="flex flex-wrap items-center gap-2">
          {room.role && (
            <Button asChild size="sm">
              <Link to={pathOf(room)}>Open conversation</Link>
            </Button>
          )}
          {room.role && <ContextLink room={room} />}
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
          {canManage && (
            <Button variant="outline" size="sm" disabled={pause.isPending} onClick={() => pause.mutate()}>
              {room.agents_paused ? 'Resume agents' : 'Pause agents'}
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
        <FormError error={pause.error ?? join.error ?? leave.error ?? remove.error} />
      </div>
      {editing && (
        <RoomForm
          initial={{
            slug: room.slug,
            name: room.name,
            topic: room.topic,
            visibility: room.visibility,
            join_policy: room.join_policy,
            wake_mode: room.wake_mode,
            context_requires_approval: room.context_requires_approval,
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
      {canManage && <RoomInvitations room={room} />}
    </div>
  )
}
