import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { useProposals } from '@/components/context/hooks'
import { ContextView } from '@/components/context/ContextView'
import { Dialog } from '@/components/Dialog'
import { RoomHeader } from '@/components/conversation/Header'
import { ConversationView } from '@/components/conversation/ConversationView'
import { FormError } from '@/components/Field'
import { Notices } from '@/components/Notices'
import { PanelAlone } from '@/components/conversation/PanelFrame'
import { PanelSettings } from '@/components/PanelSettings'
import { RoomForm, type RoomNames } from '@/components/RoomForm'
import { RoomInvitations } from '@/components/RoomInvitations'
import { RoomMembers } from '@/components/RoomMembers'
import { Row, Rows, SelectRow, SwitchRow } from '@/components/Rows'
import { Schedules } from '@/components/Schedules'
import { Section } from '@/components/Section'
import { Tabs } from '@/components/Tabs'
import { YourAgents } from '@/components/YourAgents'
import { Button } from '@/components/ui/button'
import type { Option } from '@/components/ui/select'
import { ApiError, deleteRoom, fetchJoinedRooms, fetchRoom, joinRoom, leaveRoom, updateRoom, type Room, type RoomSettings } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { pathOf, roomKeys } from '@/lib/rooms'
import { visit } from '@/lib/server'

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
  return <Inside>{(room) => <Settings key={room.id} room={room} />}</Inside>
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

const VISIBILITY: Option<RoomSettings['visibility']>[] = [
  { value: 'team', label: 'Everyone in the server', hint: 'It shows in the list of channels.' },
  { value: 'private', label: 'Only its members', hint: 'Nobody else knows that it exists.' },
]

const JOINING: Option<RoomSettings['join_policy']>[] = [
  { value: 'open', label: 'Anyone can join', hint: 'People of the server come in by themselves.' },
  { value: 'invite', label: 'By invitation', hint: 'The owner or an admin adds them.' },
]

const ANSWERS: Option<RoomSettings['wake_mode']>[] = [
  { value: 'mention', label: 'When mentioned', hint: 'They answer mentions, and replies to what they said. A bot also goes on in the threads where it was asked.' },
  { value: 'always', label: 'To any message', hint: 'They read every message as it arrives, and may answer it.' },
  { value: 'inbox', label: 'Only when they check', hint: 'Mentions wait in their inbox, and nothing alerts them.' },
]

const CONTEXT: Option<'direct' | 'approval'>[] = [
  { value: 'direct', label: 'Save directly', hint: 'What agents write in the context is saved at once.' },
  { value: 'approval', label: 'Ask for approval', hint: 'A person approves what agents write in the context.' },
]

function Settings({ room }: { room: Room }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const [editing, setEditing] = useState(false)
  const canManage = can(Permission.RoomWrite) && room.actions.includes('manage')
  const canDelete = can(Permission.RoomWrite) && room.actions.includes('delete')

  // A guest is in the server only for its channels.
  const guest = !can(Permission.TeamRead)
  const joined = useQuery({ queryKey: roomKeys.joined, queryFn: fetchJoinedRooms, enabled: guest })
  const last = guest && joined.data?.length === 1

  const goBack = async () => {
    if (last) return visit()
    await navigate('/rooms', { replace: true })
    client.removeQueries({ queryKey: roomKeys.detail(room.id) })
    void client.invalidateQueries({ queryKey: roomKeys.lists })
  }
  const change = useMutation({
    mutationFn: (settings: Parameters<typeof updateRoom>[1]) => updateRoom(room.id, settings),
    onSuccess: refresh,
  })
  const leave = useMutation({ mutationFn: () => leaveRoom(room.id), onSuccess: goBack })
  const remove = useMutation({ mutationFn: () => deleteRoom(room.id), onSuccess: goBack })
  const row = { readOnly: !canManage, disabled: change.isPending }

  return (
    <div className="space-y-10">
      <h2 className="sr-only">Settings of #{room.slug}</h2>
      <Section title="General">
        <Rows label="General">
          <Row title={room.name} hint={room.topic ? `#${room.slug} · ${room.topic}` : `#${room.slug}`}>
            {canManage && (
              <Button variant="outline" size="sm" aria-label="Edit name and topic" onClick={() => setEditing(true)}>
                Edit
              </Button>
            )}
          </Row>
          <SelectRow
            title="Who can see it"
            {...row}
            value={room.visibility}
            options={VISIBILITY}
            // Nobody could find a private one to join it.
            onChange={(visibility) => change.mutate({ visibility, ...(visibility === 'private' && { join_policy: 'invite' }) })}
          />
          {room.visibility === 'team' && (
            <SelectRow
              title="How people join"
              {...row}
              value={room.join_policy}
              options={JOINING}
              onChange={(join_policy) => change.mutate({ join_policy })}
            />
          )}
        </Rows>
      </Section>
      <Section title="Agents" about="Each person also decides who their own agent answers.">
        <Rows label="Agents">
          <SelectRow
            title="When they answer"
            {...row}
            value={room.wake_mode}
            options={ANSWERS}
            onChange={(wake_mode) => change.mutate({ wake_mode })}
          />
          <SelectRow
            title="Changes to the context"
            {...row}
            value={room.context_requires_approval ? 'approval' : 'direct'}
            options={CONTEXT}
            onChange={(how) => change.mutate({ context_requires_approval: how === 'approval' })}
          />
          <SwitchRow
            title="Pause all agents"
            hint="Nobody’s agent answers here until you turn this off. Messages wait in their inbox."
            {...row}
            checked={room.agents_paused}
            onChange={(agents_paused) => change.mutate({ agents_paused })}
          />
        </Rows>
        <FormError error={change.error} />
        <YourAgents room={room} />
      </Section>
      <RoomMembers room={room} />
      {canManage && <Notices room={room} />}
      {canManage && <PanelSettings room={room} />}
      {can(Permission.MessageSend) && room.actions.includes('post') && <Schedules room={room} />}
      {canManage && <RoomInvitations room={room} />}
      {(room.role !== 'owner' || canDelete) && (
        <Section title={canDelete ? 'Delete' : 'Leave'}>
          <Rows label={canDelete ? 'Delete' : 'Leave'}>
            {room.role !== 'owner' && (
              <Row
                title="Leave this channel"
                hint={last ? 'It is your only channel, so you also leave the server.' : 'Your agents leave with you.'}
              >
                <ConfirmButton
                  label="Leave channel"
                  question={last ? 'Leave the channel and the server, along with your agents?' : 'Leave, along with your agents?'}
                  disabled={leave.isPending}
                  onConfirm={() => leave.mutate()}
                />
              </Row>
            )}
            {canDelete && (
              <Row title="Delete this channel" hint="Its messages, files and context are deleted for everyone.">
                <ConfirmButton
                  danger
                  label="Delete channel"
                  question="Delete it for everyone? This cannot be undone."
                  disabled={remove.isPending}
                  onConfirm={() => remove.mutate()}
                />
              </Row>
            )}
          </Rows>
          <FormError error={leave.error ?? remove.error} />
        </Section>
      )}
      {editing && <EditDialog room={room} onClose={() => setEditing(false)} />}
    </div>
  )
}

function EditDialog({ room, onClose }: { room: Room; onClose: () => void }) {
  const refresh = useRefresh()
  const save = useMutation({
    mutationFn: (names: RoomNames) => updateRoom(room.id, names),
    onSuccess: async () => {
      await refresh()
      onClose()
    },
  })
  return (
    <Dialog title={`Edit #${room.slug}`} onClose={onClose}>
      <RoomForm
        initial={{ slug: room.slug, name: room.name, topic: room.topic }}
        submitLabel="Save"
        pending={save.isPending}
        error={save.error}
        onSubmit={(names) => save.mutate(names)}
        onCancel={onClose}
      />
    </Dialog>
  )
}
