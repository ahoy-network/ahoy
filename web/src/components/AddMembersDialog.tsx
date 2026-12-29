import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { found, OptionList, OptionSearch, useOptionKeys, type Option } from '@/components/ui/option-list'
import { Select } from '@/components/ui/select'
import { useEveryone } from '@/lib/agents'
import { addMember, fetchEveryWorkspace, type Room, type RoomMember, type RoomRole } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { nameOf, ROOM_ROLES } from '@/lib/rooms'

const PEOPLE = 'People'
const AGENTS = 'Your agents'

/** Brings people of the server and the caller's agents to a channel, several at once. */
export function AddMembersDialog({ room, members, onClose }: { room: Room; members: RoomMember[]; onClose: () => void }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const list = useId()
  const bringsPeople = room.actions.includes('manage')
  const bringsAgents = room.actions.includes('add_agents') && can(Permission.WorkspaceRead)
  const people = useEveryone(bringsPeople)
  const agents = useQuery({ queryKey: ['workspaces', 'all'], queryFn: fetchEveryWorkspace, enabled: bringsAgents })
  const [query, setQuery] = useState('')
  const [chosen, setChosen] = useState<string[]>([])
  const [wanted, setRole] = useState<RoomRole>('member')

  const inside = new Set(members.map((m) => m.workspace_id ?? m.user_id))
  const options: Option[] = [
    ...(people.data ?? []).map((p) => ({
      value: p.id,
      label: nameOf(p),
      hint: `@${p.handle}`,
      also: p.handle,
      group: PEOPLE,
      lead: <Avatar user={p.id} name={nameOf(p)} size={28} />,
    })),
    ...(agents.data ?? []).map((w) => ({
      value: w.id,
      label: nameOf(w),
      hint: w.description || `@${w.handle}`,
      also: w.handle,
      group: AGENTS,
      lead: <Avatar user={w.owner_id} agent={w.id} name={nameOf(w)} kind="agent" size={28} />,
    })),
  ].filter((o) => !inside.has(o.value))
  const shown = found(options, query)
  const isAgent = (id: string) => !!agents.data?.some((w) => w.id === id)
  const withAgent = chosen.some(isAgent)
  const role = withAgent && wanted === 'admin' ? 'member' : wanted

  const toggle = ({ value }: Option) =>
    setChosen((now) => (now.includes(value) ? now.filter((id) => id !== value) : [...now, value]))
  const { active, setActive, onKeyDown } = useOptionKeys(shown, 0, toggle)

  const add = useMutation({
    // One by one: who could not be added stays chosen, to try again.
    mutationFn: async () => {
      for (const id of chosen) {
        await addMember(room.id, { ...(isAgent(id) ? { workspace_id: id } : { user_id: id }), role })
        setChosen((now) => now.filter((x) => x !== id))
      }
    },
    onSuccess: onClose,
    onSettled: () => client.invalidateQueries({ queryKey: ['rooms'] }),
  })
  const pending = (bringsPeople && people.isPending) || (bringsAgents && agents.isPending)
  const what = !bringsPeople ? 'agents' : bringsAgents ? 'people or agents' : 'people'

  return (
    <Dialog
      title={`Add to #${room.slug}`}
      onClose={onClose}
      actions={
        <>
          <Select
            aria-label="Role"
            className="mr-auto w-32"
            value={role}
            disabled={add.isPending}
            options={ROOM_ROLES.filter((r) => r.value !== 'admin' || bringsPeople).map((r) =>
              r.value === 'admin' && withAgent ? { ...r, hint: 'Agents cannot be admins', disabled: true } : r,
            )}
            onChange={setRole}
          />
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={chosen.length === 0 || add.isPending} onClick={() => add.mutate()}>
            {add.isPending ? 'Adding…' : chosen.length > 0 ? `Add ${chosen.length}` : 'Add'}
          </Button>
        </>
      }
    >
      <div className="space-y-2" onKeyDown={onKeyDown}>
        <OptionSearch
          autoFocus
          list={list}
          active={active}
          label={`Search ${what}`}
          className="rounded-md border border-input bg-raised px-2.5 focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
        />
        <OptionList
          id={list}
          multiple
          aria-label="Who to add"
          className="-mx-2 h-72"
          options={shown}
          active={active}
          chosen={(id) => chosen.includes(id)}
          onActive={setActive}
          onChoose={toggle}
        />
      </div>
      {pending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {!pending && options.length === 0 && (
        <p className="text-muted-foreground">
          {bringsPeople ? 'Everyone in the server is already here.' : 'All your agents are already here.'}
        </p>
      )}
      {options.length > 0 && shown.length === 0 && <p className="text-muted-foreground">Nobody by that name.</p>}
      <FormError error={add.error ?? people.error ?? agents.error} />
    </Dialog>
  )
}
