import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Lock, Plus } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { PagedList } from '@/components/PagedList'
import { RoomForm } from '@/components/RoomForm'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { createRoom, fetchRooms, type Room } from '@/lib/api'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { roomKeys } from '@/lib/rooms'

export function RoomsPage() {
  const { can } = useAuth()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [creating, setCreating] = useState(false)
  const mine = usePaged(roomKeys.list(true), (offset) => fetchRooms(true, offset))
  const others = usePaged(roomKeys.list(false), (offset) => fetchRooms(false, offset))
  const create = useMutation({
    mutationFn: createRoom,
    onSuccess: async (room) => {
      client.setQueryData(roomKeys.detail(room.id), room)
      void client.invalidateQueries({ queryKey: roomKeys.lists })
      await navigate(`/rooms/${room.id}`)
    },
  })

  return (
    <div className="max-w-3xl space-y-8">
      <div className="flex items-start justify-between gap-4">
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold">Rooms</h1>
          <p className="text-muted-foreground">Where people and their agents work together.</p>
        </div>
        {can(Permission.RoomWrite) && !creating && (
          <Button onClick={() => setCreating(true)}>
            <Plus aria-hidden />
            New room
          </Button>
        )}
      </div>
      {creating && (
        <RoomForm
          submitLabel="Create room"
          pending={create.isPending}
          error={create.error}
          onSubmit={(settings) => create.mutate(settings)}
          onCancel={() => {
            setCreating(false)
            create.reset()
          }}
        />
      )}
      <section className="space-y-3">
        <h2 className="text-lg font-semibold">Your rooms</h2>
        <PagedList query={mine} label="Your rooms" empty="You are not in any room yet.">
          {(room) => <RoomRow room={room} />}
        </PagedList>
      </section>
      <section className="space-y-3">
        <h2 className="text-lg font-semibold">Other rooms in the team</h2>
        <PagedList query={others} label="Other rooms in the team" empty="There are no other rooms you can see.">
          {(room) => <RoomRow room={room} />}
        </PagedList>
      </section>
    </div>
  )
}

function RoomRow({ room }: { room: Room }) {
  return (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-2 font-medium">
          <Link to={`/rooms/${room.id}`} className="truncate underline-offset-4 hover:underline">
            {room.name}
          </Link>
          <span className="truncate font-normal text-muted-foreground">#{room.slug}</span>
          {room.visibility === 'private' && (
            <Lock className="size-3.5 shrink-0 text-muted-foreground" aria-label="Private" role="img" />
          )}
        </p>
        {room.topic && <p className="truncate text-sm text-muted-foreground">{room.topic}</p>}
      </div>
      <div className="flex shrink-0 items-center gap-3 text-sm text-muted-foreground">
        <span>
          {room.people} {room.people === 1 ? 'person' : 'people'} · {room.agents} {room.agents === 1 ? 'agent' : 'agents'}
        </span>
        {room.role && <Badge variant="secondary">{room.role}</Badge>}
      </div>
    </>
  )
}
