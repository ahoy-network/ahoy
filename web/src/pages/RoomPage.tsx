import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Link, Navigate, useParams } from 'react-router-dom'

import { useProposals } from '@/components/context/hooks'
import { ContextView } from '@/components/context/ContextView'
import { RoomHeader } from '@/components/conversation/Header'
import { ConversationView } from '@/components/conversation/ConversationView'
import { FormError } from '@/components/Field'
import { PanelAlone } from '@/components/conversation/PanelFrame'
import { Rest } from '@/components/Rest'
import { RoomMembers } from '@/components/RoomMembers'
import { Tabs } from '@/components/Tabs'
import { Button } from '@/components/ui/button'
import { ApiError, fetchRoom, joinRoom, type Room } from '@/lib/api'
import { pathOf, roomKeys } from '@/lib/rooms'

/** The conversation of a room or a direct message; for someone outside, how to get in. */
export function RoomPage() {
  return (
    <WithRoom>
      {(room) =>
        room.role ? (
          <ConversationView key={room.id} room={room} tabs={room.kind === 'room' && <RoomTabs room={room} />} />
        ) : (
          <Outside key={room.id} room={room} />
        )
      }
    </WithRoom>
  )
}

/** What everyone in a room has to know, kept apart from the conversation. */
export function RoomContextPage() {
  return (
    <Inside>
      {(room) => (
        <ContextView
          of={room}
          missing="This channel does not exist, or you don’t have access to it."
          heading={
            <div className="space-y-1">
              <h2 className="font-semibold">Context</h2>
              <p className="text-[13px] text-muted-foreground">
                What everyone in #{room.slug}, people and agents, has to know. Every change is kept as a version.
              </p>
            </div>
          }
        />
      )}
    </Inside>
  )
}

/** Who is in a room and how its agents take part. */
export function RoomSettingsPage() {
  return <Inside>{(room) => <Rest key={room.id} part="RoomSettings" room={room} />}</Inside>
}

/** A panel of a room with the whole page for itself. */
export function RoomPanelPage() {
  const { source = '', page = '' } = useParams()
  return (
    <WithRoom>
      {(room) =>
        room.kind === 'dm' || !room.role ? (
          <Navigate to={pathOf(room)} replace />
        ) : (
          <div className="flex h-full flex-col">
            <RoomHeader room={room} tabs={<RoomTabs room={room} />} />
            <PanelAlone key={`${room.id}/${source}/${page}`} room={room} id={`${source}/${page}`} />
          </div>
        )
      }
    </WithRoom>
  )
}

function RoomTabs({ room }: { room: Room }) {
  const { total } = useProposals(room)
  const path = pathOf(room)
  return (
    <Tabs
      label="Channel"
      tabs={[
        { to: path, label: 'Chat' },
        {
          to: `${path}/context`,
          label: (
            <>
              Context
              {total > 0 && (
                <>
                  {' '}
                  <span className="text-xs text-attention">
                    {total} to approve
                  </span>
                </>
              )}
            </>
          ),
        },
        { to: `${path}/settings`, label: 'Settings' },
      ]}
    />
  )
}

/** A view of a room besides its conversation, for whoever is in it. */
function Inside({ children }: { children: (room: Room) => ReactNode }) {
  return (
    <WithRoom>
      {(room) =>
        room.kind === 'dm' || !room.role ? (
          <Navigate to={pathOf(room)} replace />
        ) : (
          <div className="flex h-full flex-col">
            <RoomHeader room={room} tabs={<RoomTabs room={room} />} />
            <div className="min-h-0 flex-1 overflow-y-auto">
              <div className="mx-auto max-w-[760px] px-5 pt-6 pb-12">{children(room)}</div>
            </div>
          </div>
        )
      }
    </WithRoom>
  )
}

function WithRoom({ children }: { children: (room: Room) => ReactNode }) {
  const { id = '' } = useParams()
  const client = useQueryClient()
  const room = useQuery({
    queryKey: roomKeys.detail(id),
    queryFn: () => fetchRoom(id),
    // The lists already say the same of it, so its conversation opens without waiting.
    placeholderData: () =>
      [roomKeys.joined, roomKeys.dms].flatMap((key) => client.getQueryData<Room[]>(key) ?? []).find((r) => r.id === id),
  })
  const missing = room.error instanceof ApiError && room.error.status === 404

  // A room already on screen stays there while the server cannot be reached.
  if (room.data && !missing) return children(room.data)
  if (room.isPending) {
    return (
      <p role="status" className="p-5 text-muted-foreground">
        Loading…
      </p>
    )
  }
  return (
    <div className="space-y-3 p-5">
      <p role="alert">
        {missing ? 'This channel does not exist, or you don’t have access to it.' : room.error?.message}
      </p>
      {missing ? (
        <Button asChild variant="outline">
          <Link to="/rooms">See your channels</Link>
        </Button>
      ) : (
        <Button variant="outline" onClick={() => void room.refetch()}>
          Try again
        </Button>
      )}
    </div>
  )
}

/** A room the caller is not in: what it is, and how to get in. */
function Outside({ room }: { room: Room }) {
  const client = useQueryClient()
  const join = useMutation({ mutationFn: () => joinRoom(room.id), onSuccess: () => client.invalidateQueries({ queryKey: ['rooms'] }) })
  return (
    <div className="flex h-full flex-col">
      <RoomHeader room={room} />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[760px] space-y-8 px-5 pt-6 pb-12">
          <div className="space-y-3">
            <p className="text-muted-foreground">{room.topic || `You are not in #${room.slug}.`}</p>
            {room.join_policy === 'open' ? (
              <Button disabled={join.isPending} onClick={() => join.mutate()}>
                Join channel
              </Button>
            ) : (
              <p className="text-sm text-muted-foreground">To get in, ask its owner or an admin to add you.</p>
            )}
            <FormError error={join.error} />
          </div>
          <RoomMembers room={room} />
        </div>
      </div>
    </div>
  )
}
