import { Lock, Plus } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { BackButton } from '@/components/BackButton'
import { NewChannel } from '@/components/NewChannel'
import { Page } from '@/components/Page'
import { PagedList } from '@/components/PagedList'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { fetchRooms, type Room } from '@/lib/api'
import { useMayCreateRooms } from '@/lib/creation'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { roleName, roomKeys } from '@/lib/rooms'

export function RoomsPage() {
  const { can } = useAuth()
  const member = can(Permission.TeamRead) // a guest has only the ones they were brought to
  const creates = useMayCreateRooms()
  const [creating, setCreating] = useState(false)
  const mine = usePaged(roomKeys.list(true), (offset) => fetchRooms(true, offset))
  const others = usePaged(roomKeys.list(false), (offset) => fetchRooms(false, offset))

  return (
    <Page
      title="Channels"
      back={<BackButton />}
      about="Where people and their agents work together."
      actions={
        creates && (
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
      {creating && <NewChannel onClose={() => setCreating(false)} />}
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
