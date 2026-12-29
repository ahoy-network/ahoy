import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { MadeInvitation } from '@/components/MadeInvitation'
import { Button } from '@/components/ui/button'
import { OptionList, OptionSearch, useOptionKeys, type Option } from '@/components/ui/option-list'
import { Segmented } from '@/components/ui/segmented'
import { Select } from '@/components/ui/select'
import { useEveryone } from '@/lib/agents'
import {
  addMember,
  fetchEveryWorkspace,
  inviteByEmail,
  type IssuedInvitation,
  type Room,
  type RoomMember,
  type RoomRole,
} from '@/lib/api'
import { addressesIn, isAddress } from '@/lib/invitations'
import { Permission } from '@/lib/permissions'
import { nameOf, ROOM_ROLES } from '@/lib/rooms'
import { matches } from '@/lib/search'

const NEW = 'Not in the server yet'
const PEOPLE = 'People'
const AGENTS = 'Your agents'

/**
 * Brings people and the caller's agents to a channel, several at once. An email
 * that nobody in the server has invites its owner to both.
 */
export function AddMembersDialog({ room, members, onClose }: { room: Room; members: RoomMember[]; onClose: () => void }) {
  const { me, can } = useAuth()
  const client = useQueryClient()
  const list = useId()
  const bringsPeople = room.actions.includes('manage')
  const bringsAgents = room.actions.includes('add_agents') && can(Permission.WorkspaceRead)
  const invites = bringsPeople && can(Permission.PeopleInvite)
  const people = useEveryone(bringsPeople)
  const agents = useQuery({ queryKey: ['workspaces', 'all'], queryFn: fetchEveryWorkspace, enabled: bringsAgents })
  const [query, setQuery] = useState('')
  const [chosen, setChosen] = useState<string[]>([])
  const [made, setMade] = useState<IssuedInvitation[]>([])
  const [wanted, setRole] = useState<RoomRole>('member')
  const [as, setAs] = useState<'member' | 'guest'>('member')

  const server = me?.tenant.name ?? 'the server'
  const inside = new Set(members.map((m) => m.workspace_id ?? m.user_id))
  const typed = addressesIn(query).filter(isAddress)
  const known = new Map(people.data?.map((p) => [p.email.toLowerCase(), p]))
  const strangers = people.data && bringsPeople ? typed.filter((a) => !known.has(a)) : []
  const invited = chosen.filter(isAddress)
  const everyone: Option[] = [
    ...(invites ? [...new Set([...invited, ...strangers])] : []).map((email) => ({
      value: email,
      label: email,
      hint: `Invite to ${server} and #${room.slug}`,
      group: NEW,
      lead: <Avatar user="" name={email} size={28} />,
    })),
    ...(people.data ?? []).map((p) => ({
      value: p.id,
      label: nameOf(p),
      hint: `@${p.handle}${p.guest ? ' · Guest' : ''}`,
      also: `${p.handle} ${p.email}`,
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
  ]
  const options = everyone.filter((o) => !inside.has(o.value))
  const searches = typed.length > 0 ? typed : [query]
  const shown = options.filter((o) => searches.some((q) => matches(`${o.label} ${o.also ?? ''}`, q)))
  const isAgent = (id: string) => !!agents.data?.some((w) => w.id === id)
  const withAgent = chosen.some(isAgent)
  const withGuest = (invited.length > 0 && as === 'guest') || chosen.some((id) => people.data?.some((p) => p.id === id && p.guest))
  const role = (withAgent || withGuest) && wanted === 'admin' ? 'member' : wanted

  const { active, setActive, onKeyDown } = useOptionKeys(shown, 0, toggle)
  function toggle({ value }: Option) {
    setChosen((now) => (now.includes(value) ? now.filter((id) => id !== value) : [...now, value]))
    // The next one is another address, not more of this one.
    if (value === query.trim().toLowerCase()) setQuery('')
  }

  const add = useMutation({
    // One by one: who could not be added stays chosen, to try again.
    mutationFn: async () => {
      for (const id of chosen) {
        if (isAddress(id)) {
          const invitation = await inviteByEmail(room.id, { email: id, role, guest: as === 'guest' })
          setMade((now) => [...now, invitation])
        } else await addMember(room.id, { ...(isAgent(id) ? { workspace_id: id } : { user_id: id }), role })
        setChosen((now) => now.filter((x) => x !== id))
      }
      return invited.length > 0
    },
    // A link is shown once, so whoever got one closes this.
    onSuccess: (withLinks) => {
      if (!withLinks && made.length === 0) onClose()
    },
    onSettled: () => client.invalidateQueries({ queryKey: ['rooms'] }),
  })
  const pending = (bringsPeople && people.isPending) || (bringsAgents && agents.isPending)
  const what = !bringsPeople ? 'agents' : bringsAgents ? 'people or agents' : 'people'

  if (made.length > 0 && chosen.length === 0 && !add.isPending) {
    return (
      <Dialog title={made.length > 1 ? 'Share their links' : 'Share the link'} onClose={onClose} actions={<Button onClick={onClose}>Done</Button>}>
        <Made made={made} />
      </Dialog>
    )
  }

  const already = strangers.length === 0 && shown.length === 0 && typed.some((a) => inside.has(known.get(a)?.id ?? ''))
  const nobody = already
    ? 'They are already here.'
    : strangers.length > 0
      ? 'They are not in the server. Ask an administrator of the server to invite them.'
      : invites
        ? 'Nobody by that name. To invite someone new, type their whole email.'
        : 'Nobody by that name.'

  const everybody = bringsPeople
    ? `Everyone in the server is already here.${invites ? ' To invite someone new, type their email.' : ''}`
    : 'All your agents are already here.'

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
              r.value === 'admin' && (withAgent || withGuest)
                ? { ...r, hint: `${withAgent ? 'Agents' : 'Guests of the server'} cannot be admins`, disabled: true }
                : r,
            )}
            onChange={setRole}
          />
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={chosen.length === 0 || add.isPending} onClick={() => add.mutate()}>
            {add.isPending ? 'Adding…' : chosen.length > 0 ? `${invited.length === chosen.length ? 'Invite' : 'Add'} ${chosen.length}` : 'Add'}
          </Button>
        </>
      }
    >
      <div className="space-y-2" onKeyDown={onKeyDown}>
        <OptionSearch
          autoFocus
          list={list}
          active={active}
          label={`Search ${what}${invites ? ', or type an email' : ''}`}
          className="rounded-md border border-input bg-raised px-2.5 focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
        />
        {shown.length > 0 ? (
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
        ) : (
          <p role="status" className="h-72 py-2 text-muted-foreground">
            {pending ? 'Loading…' : query ? nobody : everybody}
          </p>
        )}
      </div>
      {invited.length > 0 && (
        <div className="space-y-2 rounded-lg border bg-muted px-3 py-2.5 text-[13px]">
          <Segmented
            label="How they join the server"
            value={as}
            options={[
              { value: 'member', label: `Member of ${server}` },
              { value: 'guest', label: `Guest, only in #${room.slug}` },
            ]}
            onChange={setAs}
          />
          <p role="status">
            <strong>{invited.join(', ')}</strong> will join <strong>{server}</strong>, as a {as}, and <strong>#{room.slug}</strong>.{' '}
            {as === 'guest'
              ? 'They will read everything said in this channel, also from before, and find only the people and agents in it. They can bring their agents here.'
              : 'They will see the people and the open channels of the server.'}{' '}
            You get a link to share with {invited.length > 1 ? 'each one' : 'them'}.
          </p>
        </div>
      )}
      {made.length > 0 && <Made made={made} />}
      <FormError error={add.error ?? people.error ?? agents.error} />
    </Dialog>
  )
}

function Made({ made }: { made: IssuedInvitation[] }) {
  return (
    <ul aria-label="Invited" className="space-y-4">
      {made.map((i) => (
        <li key={i.id}>
          <MadeInvitation invitation={i} />
        </li>
      ))}
    </ul>
  )
}
