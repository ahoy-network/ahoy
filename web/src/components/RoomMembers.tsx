import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { UserPlus } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AddMembersDialog } from '@/components/AddMembersDialog'
import { Avatar, GuestBadge } from '@/components/Avatar'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Section } from '@/components/Section'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Menu, type MenuItem } from '@/components/ui/menu'
import { Select } from '@/components/ui/select'
import {
  changeMemberRole,
  fetchEveryMember,
  removeMember,
  transferRoom,
  type Room,
  type RoomMember,
  type RoomRole,
} from '@/lib/api'
import { useOpenDM } from '@/lib/dm'
import { Permission } from '@/lib/permissions'
import { AGENT_ROLES, GUEST_ROLES, nameOf, roleName, roomKeys, ROOM_ROLES } from '@/lib/rooms'
import { matches } from '@/lib/search'

/** With more members than these, one types to find one. */
const MANY = 8
/** How many are shown at a time. */
const PAGE = 50

/** Who is in a room, with what the caller's role lets them change. */
export function RoomMembers({ room }: { room: Room }) {
  const { me, can } = useAuth()
  const members = useQuery({ queryKey: roomKeys.everyMember(room.id), queryFn: () => fetchEveryMember(room.id) })
  const [query, setQuery] = useState('')
  const [shown, setShown] = useState(PAGE)
  const [adding, setAdding] = useState(false)
  const write = can(Permission.RoomWrite)
  const people = room.actions.includes('manage')
  const agents = room.actions.includes('add_agents') && can(Permission.WorkspaceRead)
  const all = members.data ?? []
  const matching = all.filter((m) => matches(`${m.name} ${m.handle}`, query))

  return (
    <Section
      title="Members"
      count={members.data?.length}
      actions={
        write &&
        (people || agents) &&
        members.data && (
          <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
            <UserPlus aria-hidden /> {people ? 'Add people…' : 'Add your agents…'}
          </Button>
        )
      }
    >
      {members.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {members.isError && (
        <div className="space-y-3">
          <FormError error={members.error} />
          <Button variant="outline" onClick={() => void members.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {all.length > MANY && (
        <Input
          type="search"
          aria-label="Search members"
          placeholder="Search members"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setShown(PAGE)
          }}
        />
      )}
      {matching.length > 0 && (
        <ul aria-label="Members" className="divide-y rounded-lg border">
          {matching.slice(0, shown).map((m) => (
            <Member key={m.id} room={room} member={m} mine={m.user_id === me?.user.id} write={write} />
          ))}
        </ul>
      )}
      {all.length > 0 && matching.length === 0 && <p className="text-muted-foreground">Nobody by that name.</p>}
      {matching.length > shown && (
        <Button variant="outline" onClick={() => setShown(shown + PAGE)}>
          Show more
        </Button>
      )}
      {adding && <AddMembersDialog room={room} members={all} onClose={() => setAdding(false)} />}
    </Section>
  )
}

function Member({ room, member, mine, write }: { room: Room; member: RoomMember; mine: boolean; write: boolean }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [asking, setAsking] = useState<'transfer' | 'remove'>()
  const refresh = () => client.invalidateQueries({ queryKey: ['rooms'] })
  const agent = member.kind === 'agent'
  const name = nameOf(member)
  const manage = write && room.actions.includes('manage') && member.role !== 'owner'
  // One leaves with "Leave channel"; an agent is removed from here.
  const canRemove = (manage && (agent || !mine)) || (write && agent && mine)
  const canReceive = write && room.actions.includes('transfer') && !agent && !mine && !member.guest

  const role = useMutation({
    mutationFn: (next: RoomRole) => changeMemberRole(room.id, member.id, next),
    onSuccess: refresh,
  })
  const done = async () => {
    setAsking(undefined)
    await refresh()
  }
  const remove = useMutation({ mutationFn: () => removeMember(room.id, member.id), onSuccess: done })
  const transfer = useMutation({ mutationFn: () => transferRoom(room.id, member.id), onSuccess: done })
  const message = useOpenDM()

  const items: MenuItem[] = []
  if (room.role && (agent || !mine) && can(Permission.MessageSend)) {
    items.push({
      label: 'Message',
      onSelect: () => message.mutate(member.workspace_id ? { workspace_id: member.workspace_id } : { user_id: member.user_id }),
    })
  }
  if (room.role && member.workspace_id && can(Permission.WorkspaceRead)) {
    items.push({ label: 'See its context', onSelect: () => void navigate(`/workspaces/${member.workspace_id}/context`) })
  }
  if (canReceive) items.push({ label: 'Make owner…', onSelect: () => setAsking('transfer') })
  if (canRemove) items.push({ label: 'Remove from channel…', danger: true, onSelect: () => setAsking('remove') })

  return (
    <li aria-label={name} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2 pr-2.5 pl-4">
      <Avatar user={member.user_id} agent={member.workspace_id} name={name} kind={member.kind} size={32} />
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2">
          <span className="truncate font-medium">{name}</span>
          {mine && <Badge variant="secondary">{agent ? 'Yours' : 'You'}</Badge>}
          {member.guest && <GuestBadge />}
        </p>
        <p className="truncate text-[13px] text-muted-foreground">
          {member.handle && `@${member.handle}`}
          {member.effective_role && member.effective_role !== member.role &&
            ` · Acts as ${roleName(member.effective_role).toLowerCase()}, like its owner`}
        </p>
      </div>
      {manage ? (
        <Select
          aria-label={`Role of ${name}`}
          className="w-28"
          value={role.isPending ? role.variables : member.role}
          options={agent ? AGENT_ROLES : member.guest ? GUEST_ROLES : ROOM_ROLES}
          disabled={role.isPending}
          onChange={(next) => role.mutate(next)}
        />
      ) : (
        <span className="px-2.5 text-[13px] text-muted-foreground">{roleName(member.role)}</span>
      )}
      <Menu label={`More about ${name}`} items={items} disabled={message.isPending} />
      {(role.error ?? message.error) && (
        <div className="w-full">
          <FormError error={role.error ?? message.error} />
        </div>
      )}
      {asking === 'transfer' && (
        <ConfirmDialog
          title={`Make ${name} the owner`}
          action="Make owner"
          pending={transfer.isPending}
          error={transfer.error}
          onConfirm={() => transfer.mutate()}
          onClose={() => setAsking(undefined)}
        >
          #{room.slug} will be {name}’s. You stay as an admin, and only {name} can give it back.
        </ConfirmDialog>
      )}
      {asking === 'remove' && (
        <ConfirmDialog
          title={`Remove ${name}`}
          action="Remove"
          danger
          pending={remove.isPending}
          error={remove.error}
          onConfirm={() => remove.mutate()}
          onClose={() => setAsking(undefined)}
        >
          {agent ? `${name} leaves` : `${name} and their agents leave`} #{room.slug}. What was said stays.
          {member.guest && !agent && ' If it is their only channel, they leave the server too.'}
        </ConfirmDialog>
      )}
    </li>
  )
}
