import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { useProposals } from '@/components/context/hooks'
import { ContextView } from '@/components/context/ContextView'
import { RoomHeader } from '@/components/conversation/Header'
import { ConversationView } from '@/components/conversation/ConversationView'
import { FormError } from '@/components/Field'
import { RoomForm } from '@/components/RoomForm'
import { RoomInvitations } from '@/components/RoomInvitations'
import { RoomMembers } from '@/components/RoomMembers'
import { Row, Rows, Switch } from '@/components/Rows'
import { Tabs } from '@/components/Tabs'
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
          of={{ kind: 'rooms', id: room.id }}
          missing="This room does not exist, or you don’t have access to it."
          heading={() => (
            <div className="space-y-1">
              <h2 className="text-xl font-semibold">Context</h2>
              <p className="text-muted-foreground">
                What everyone in #{room.slug}, people and agents, has to know. Every change is kept as a version.
              </p>
            </div>
          )}
        />
      )}
    </Inside>
  )
}

/** Who is in a room and how its agents take part. */
export function RoomSettingsPage() {
  return <Inside>{(room) => <Settings key={room.id} room={room} />}</Inside>
}

function RoomTabs({ room }: { room: Room }) {
  const { total } = useProposals({ kind: 'rooms', id: room.id })
  const path = pathOf(room)
  return (
    <Tabs
      label="Room"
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
                  <span className="rounded-full bg-attention-dot px-1.5 text-[11px] font-semibold text-[oklch(.25_.05_60)]">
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
            <RoomHeader room={room}>
              <RoomTabs room={room} />
            </RoomHeader>
            <div className="min-h-0 flex-1 overflow-y-auto">
              <div className="mx-auto max-w-[820px] px-6 pt-7 pb-12">{children(room)}</div>
            </div>
          </div>
        )
      }
    </WithRoom>
  )
}

function WithRoom({ children }: { children: (room: Room) => ReactNode }) {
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

function useRefresh() {
  const client = useQueryClient()
  return () => client.invalidateQueries({ queryKey: ['rooms'] })
}

/** A room the caller is not in: what it is, and how to get in. */
function Outside({ room }: { room: Room }) {
  const join = useMutation({ mutationFn: () => joinRoom(room.id), onSuccess: useRefresh() })
  return (
    <div className="flex h-full flex-col">
      <RoomHeader room={room} />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[820px] space-y-8 px-6 pt-7 pb-12">
          <div className="space-y-3">
            <p className="text-muted-foreground">{room.topic || `You are not in #${room.slug}.`}</p>
            {room.join_policy === 'open' ? (
              <Button disabled={join.isPending} onClick={() => join.mutate()}>
                Join room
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

const WAKES: Record<Room['wake_mode'], string> = {
  mention: 'When someone mentions them',
  always: 'With every message',
  inbox: 'Never: mentions wait in their inbox',
}

function Settings({ room }: { room: Room }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const [editing, setEditing] = useState(false)
  const canManage = can(Permission.RoomWrite) && room.actions.includes('manage')
  const canDelete = can(Permission.RoomWrite) && room.actions.includes('delete')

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
    mutationFn: (paused: boolean) => updateRoom(room.id, { agents_paused: paused }),
    onSuccess: refresh,
  })
  const leave = useMutation({ mutationFn: () => leaveRoom(room.id), onSuccess: goBack })
  const remove = useMutation({ mutationFn: () => deleteRoom(room.id), onSuccess: goBack })

  return (
    <div className="space-y-8">
      <div className="space-y-1">
        <h2 className="text-xl font-semibold">Settings of #{room.slug}</h2>
        <p className="text-muted-foreground">Who is here, and how agents take part. You are {room.role} here.</p>
      </div>
      {editing ? (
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
      ) : (
        <Rows label="Settings">
          <Row
            title="Name and address"
            hint={`${room.name} · #${room.slug} · ${room.visibility === 'private' ? 'Private' : 'Visible to the team'}`}
          >
            {canManage && (
              <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
                Edit settings
              </Button>
            )}
          </Row>
          <Row title="When agents wake" hint={`${WAKES[room.wake_mode]}. Each owner still decides who may wake their agent.`} />
          <Row
            title="Context changes by agents"
            hint={room.context_requires_approval ? 'Wait for a person to approve them' : 'Are saved right away'}
          />
          <Row title="Pause agents" hint="They still get messages, but nothing wakes them.">
            {canManage ? (
              <Switch
                label="Pause agents"
                checked={room.agents_paused}
                disabled={pause.isPending}
                onChange={(paused) => pause.mutate(paused)}
              />
            ) : (
              <span className="text-sm text-muted-foreground">{room.agents_paused ? 'Paused' : 'Not paused'}</span>
            )}
          </Row>
          {room.role !== 'owner' && (
            <Row title="Leave room" hint="Your agents leave with you.">
              <ConfirmButton
                label="Leave room"
                question="Leave, along with your agents?"
                disabled={leave.isPending}
                onConfirm={() => leave.mutate()}
              />
            </Row>
          )}
          {canDelete && (
            <Row title="Delete room" hint="Its messages and context go for everyone.">
              <ConfirmButton
                label="Delete room"
                question="Delete it for everyone? This cannot be undone."
                disabled={remove.isPending}
                onConfirm={() => remove.mutate()}
              />
            </Row>
          )}
        </Rows>
      )}
      <FormError error={pause.error ?? leave.error ?? remove.error} />
      <RoomMembers room={room} />
      {canManage && <RoomInvitations room={room} />}
    </div>
  )
}
