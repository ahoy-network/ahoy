import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Lock, Plus } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Dialog } from '@/components/Dialog'
import { Page } from '@/components/Page'
import { PagedList } from '@/components/PagedList'
import { NewRoomForm } from '@/components/RoomForm'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { createRoom, fetchRooms, type Room } from '@/lib/api'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { roleName, roomKeys } from '@/lib/rooms'

export function RoomsPage() {
  const { can } = useAuth()
  const member = can(Permission.TeamRead) // a guest has only the ones they were brought to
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

  const close = () => {
    setCreating(false)
    create.reset()
  }

  return (
    <Page
      title="Channels"
      about="Where people and their agents work together."
      actions={
        member && can(Permission.RoomWrite) && (
          <Button onClick={() => setCreating(true)}>
            <Plus aria-hidden />
            New channel
          </Button>
        )
      }
    >
      <div className="space-y-8">
        <section className="space-y-3">
          <h2 className="font-semibold">Your channels</h2>
          <PagedList query={mine} label="Your channels" empty="You are not in any channel yet.">
            {(room) => <RoomRow room={room} />}
          </PagedList>
        </section>
        {member && (
          <section className="space-y-3">
            <h2 className="font-semibold">Other channels in the server</h2>
            <PagedList query={others} label="Other channels in the server" empty="There are no other channels you can see.">
              {(room) => <RoomRow room={room} />}
            </PagedList>
          </section>
        )}
      </div>
      {creating && (
        <Dialog title="New channel" onClose={close}>
          <NewRoomForm
            submitLabel="Create channel"
            pending={create.isPending}
            error={create.error}
            onSubmit={(settings) => create.mutate(settings)}
            onCancel={close}
          />
        </Dialog>
      )}
    </Page>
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
        {room.role && <Badge variant="secondary">{roleName(room.role)}</Badge>}
      </div>
    </>
  )
}
