import { UserPlus } from 'lucide-react'
import { useId, useState } from 'react'
import { useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { InviteDialog } from '@/components/InviteDialog'
import { Button } from '@/components/ui/button'
import { found, OptionList, OptionSearch, useOptionKeys, type Option } from '@/components/ui/option-list'
import { agentStatus, ownerName, presenceOf, useEveryone, useTeamAgents } from '@/lib/agents'
import { useOpenDM } from '@/lib/dm'
import { useInviting } from '@/lib/invitations'
import { useTouch } from '@/lib/media'
import { hereOf, seenText } from '@/lib/people'
import { nameOf } from '@/lib/rooms'

/** Everyone one may write to, who is here first: the people, then their agents and the bots. */
export function NewMessage({ onClose }: { onClose: () => void }) {
  const { me } = useAuth()
  const navigate = useNavigate()
  const list = useId()
  const touch = useTouch()
  const people = useEveryone()
  const agents = useTeamAgents()
  const invites = useInviting().may
  const open = useOpenDM(onClose)
  const [query, setQuery] = useState('')
  const [inviting, setInviting] = useState(false)

  // The caller's own agents are in the list already, each in its place.
  const others = agents.data?.filter((a) => !a.mine || a.bot) ?? []
  const first = <T,>(items: T[], here: (item: T) => boolean) => [...items].sort((a, b) => Number(here(b)) - Number(here(a)))
  const options: Option[] = [
    ...first(people.data?.filter((p) => p.id !== me?.user.id) ?? [], (p) => !!p.online).map((p) => ({
      value: p.id,
      label: nameOf(p),
      hint: [seenText(p), p.title, p.guest && 'Guest'].filter(Boolean).join(' · ') || `@${p.handle}`,
      also: p.handle,
      group: 'People',
      lead: <Avatar user={p.id} name={nameOf(p)} size={32} presence={hereOf(p)} />,
    })),
    ...first(others, (a) => !!a.session?.online).map((a) => {
      const owner = ownerName(a, people.data)
      return {
        value: a.id,
        label: nameOf(a),
        hint: `${a.bot ? 'Bot' : `${owner}’s agent`} · ${agentStatus(a, owner).text}`,
        also: `${a.handle} ${owner}`,
        group: 'Agents',
        lead: <Avatar user={a.owner_id} agent={a.id} name={nameOf(a)} kind="agent" size={32} presence={presenceOf(a)} />,
      }
    }),
  ]
  const shown = found(options, query)
  const { active, setActive, onKeyDown } = useOptionKeys(shown, 0, choose)

  function choose({ value }: Option) {
    if (open.isPending) return
    const agent = others.find((a) => a.id === value)
    if (agent?.mine) {
      onClose()
      void navigate(`/agents/${agent.id}`)
    } else open.mutate(agent ? { workspace_id: agent.id } : { user_id: value })
  }

  if (inviting) return <InviteDialog onClose={onClose} />
  return (
    <Dialog title="New message" onClose={onClose}>
      <div className="space-y-2 [--ring:var(--bg-raised)]" onKeyDown={onKeyDown}>
        <OptionSearch
          // The keyboard of a phone would cover who is here.
          autoFocus={!touch}
          list={list}
          active={active}
          label="Search people and agents"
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
            aria-label="Who to write to"
            className="-mx-2 h-80 max-h-[50dvh]"
            options={shown}
            active={active}
            chosen={() => false}
            onActive={setActive}
            onChoose={choose}
          />
        ) : (
          <p role="status" className="h-80 max-h-[50dvh] py-2 text-muted-foreground">
            {people.isPending ? 'Loading…' : query ? 'Nobody by that name.' : 'There is nobody else yet.'}
          </p>
        )}
      </div>
      <FormError error={open.error ?? people.error ?? agents.error} />
      {invites && (
        <Button variant="outline" className="w-full" onClick={() => setInviting(true)}>
          <UserPlus aria-hidden /> Invite someone new…
        </Button>
      )}
    </Dialog>
  )
}
