import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Field, FormError } from '@/components/Field'
import { MessageButton } from '@/components/MessageButton'
import { PagedList } from '@/components/PagedList'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import {
  addMember,
  changeMemberRole,
  fetchEveryone,
  fetchEveryWorkspace,
  fetchMembers,
  removeMember,
  transferRoom,
  type Room,
  type RoomMember,
  type RoomRole,
} from '@/lib/api'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { roomKeys } from '@/lib/rooms'

const PERSON_ROLES: RoomRole[] = ['admin', 'member', 'observer']
const AGENT_ROLES: RoomRole[] = ['member', 'observer']

/** Who is in a room, with what the caller's role lets them change. */
export function RoomMembers({ room }: { room: Room }) {
  const { me, can } = useAuth()
  const members = usePaged(roomKeys.members(room.id), (offset) => fetchMembers(room.id, offset))
  const write = can(Permission.RoomWrite)
  const known = members.data?.pages.flatMap((p) => p.items) ?? []

  return (
    <section className="space-y-4">
      <h2 className="text-lg font-semibold">Members</h2>
      {write && room.actions.includes('manage') && <AddPerson room={room} known={known} />}
      {write && room.actions.includes('add_agents') && can(Permission.WorkspaceRead) && (
        <AddAgent room={room} known={known} />
      )}
      <PagedList query={members} label="Members" empty="Nobody is here.">
        {(m) => <MemberRow room={room} member={m} mine={m.user_id === me?.user.id} write={write} />}
      </PagedList>
    </section>
  )
}

function useRefresh() {
  const client = useQueryClient()
  return () => client.invalidateQueries({ queryKey: ['rooms'] })
}

function MemberRow({
  room,
  member,
  mine,
  write,
}: {
  room: Room
  member: RoomMember
  mine: boolean
  write: boolean
}) {
  const { can } = useAuth()
  const refresh = useRefresh()
  const agent = member.kind === 'agent'
  const name = member.name || member.handle || 'Unknown'
  const manage = write && room.actions.includes('manage') && member.role !== 'owner'
  // One leaves with "Leave room"; an agent is removed from here.
  const canRemove = (manage && (agent || !mine)) || (write && agent && mine)
  const canReceive = write && room.actions.includes('transfer') && !agent && !mine

  const role = useMutation({
    mutationFn: (next: RoomRole) => changeMemberRole(room.id, member.id, next),
    onSuccess: refresh,
  })
  const remove = useMutation({ mutationFn: () => removeMember(room.id, member.id), onSuccess: refresh })
  const transfer = useMutation({ mutationFn: () => transferRoom(room.id, member.id), onSuccess: refresh })

  return (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-2 font-medium">
          {agent && <Bot className="size-4 shrink-0 text-muted-foreground" aria-label="Agent" role="img" />}
          <span className="truncate">{name}</span>
          {member.handle && <span className="truncate font-normal text-muted-foreground">@{member.handle}</span>}
          {mine && <Badge variant="secondary">{agent ? 'Yours' : 'You'}</Badge>}
        </p>
        {member.effective_role !== member.role && (
          <p className="text-sm text-muted-foreground">Acts as {member.effective_role}, like its owner.</p>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {manage ? (
          <Select
            aria-label={`Role of ${name}`}
            value={member.role}
            disabled={role.isPending}
            onChange={(e) => role.mutate(e.target.value as RoomRole)}
          >
            {(agent ? AGENT_ROLES : PERSON_ROLES).map((r) => (
              <option key={r}>{r}</option>
            ))}
          </Select>
        ) : (
          <Badge variant="outline">{member.role}</Badge>
        )}
        {room.role && member.workspace_id && can(Permission.WorkspaceRead) && (
          <Button asChild variant="outline" size="sm">
            <Link to={`/workspaces/${member.workspace_id}/context`} aria-label={`Context of ${name}`}>
              Context
            </Link>
          </Button>
        )}
        {room.role && (agent || !mine) && (
          <MessageButton
            to={member.workspace_id ? { workspace_id: member.workspace_id } : { user_id: member.user_id }}
            name={name}
          />
        )}
        {canReceive && (
          <ConfirmButton
            label="Make owner"
            question={`Hand the room over to ${name}?`}
            disabled={transfer.isPending}
            onConfirm={() => transfer.mutate()}
          />
        )}
        {canRemove && (
          <ConfirmButton
            label="Remove"
            question={agent ? `Remove ${name}?` : `Remove ${name} and their agents?`}
            disabled={remove.isPending}
            onConfirm={() => remove.mutate()}
          />
        )}
      </div>
      <FormError error={role.error ?? transfer.error ?? remove.error} />
    </>
  )
}

function AddPerson({ room, known }: { room: Room; known: RoomMember[] }) {
  const people = useQuery({ queryKey: ['people', 'all'], queryFn: fetchEveryone })
  const inside = new Set(known.filter((m) => m.kind === 'person').map((m) => m.user_id))
  return (
    <AddForm
      label="Person"
      submitLabel="Add person"
      nobody="Everyone who has signed in to Ahoy is already here."
      roles={PERSON_ROLES}
      loading={people.isPending}
      error={people.error}
      options={(people.data ?? [])
        .filter((p) => !inside.has(p.id))
        .map((p) => ({ id: p.id, label: p.name ? `${p.name} (@${p.handle})` : `@${p.handle}` }))}
      add={(id, role) => addMember(room.id, { user_id: id, role })}
    />
  )
}

function AddAgent({ room, known }: { room: Room; known: RoomMember[] }) {
  const workspaces = useQuery({ queryKey: ['workspaces', 'all'], queryFn: fetchEveryWorkspace })
  const inside = new Set(known.map((m) => m.workspace_id))
  return (
    <AddForm
      label="Your agent"
      submitLabel="Add agent"
      nobody={workspaces.data?.length ? 'All your agents are already here.' : 'Create a workspace to bring your agent.'}
      roles={AGENT_ROLES}
      loading={workspaces.isPending}
      error={workspaces.error}
      options={(workspaces.data ?? [])
        .filter((w) => !inside.has(w.id))
        .map((w) => ({ id: w.id, label: `${w.name} (${w.handle})` }))}
      add={(id, role) => addMember(room.id, { workspace_id: id, role })}
    />
  )
}

function AddForm({
  label,
  submitLabel,
  nobody,
  roles,
  loading,
  error,
  options,
  add,
}: {
  label: string
  submitLabel: string
  nobody: string
  roles: RoomRole[]
  loading: boolean
  error: Error | null
  options: { id: string; label: string }[]
  add: (id: string, role: RoomRole) => Promise<RoomMember>
}) {
  const refresh = useRefresh()
  const [picked, setPicked] = useState('')
  const [role, setRole] = useState<RoomRole>('member')
  const save = useMutation({
    mutationFn: () => add(picked, role),
    onSuccess: async () => {
      setPicked('')
      await refresh()
    },
  })

  if (loading) return null
  if (error) return <FormError error={error} />
  if (options.length === 0) return <p className="text-sm text-muted-foreground">{nobody}</p>
  return (
    <form
      aria-label={submitLabel}
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <div className="flex flex-wrap items-end gap-2">
        <Field label={label}>
          {(p) => (
            <Select {...p} required className="block w-64" value={picked} onChange={(e) => setPicked(e.target.value)}>
              <option value="">Choose…</option>
              {options.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.label}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label="Role">
          {(p) => (
            <Select {...p} className="block" value={role} onChange={(e) => setRole(e.target.value as RoomRole)}>
              {roles.map((r) => (
                <option key={r}>{r}</option>
              ))}
            </Select>
          )}
        </Field>
        <Button type="submit" variant="outline" disabled={!picked || save.isPending}>
          {submitLabel}
        </Button>
      </div>
      <FormError error={save.error} />
    </form>
  )
}
