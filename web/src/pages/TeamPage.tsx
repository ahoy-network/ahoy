import { Search } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AgentBadge, Avatar } from '@/components/Avatar'
import { MessageButton } from '@/components/MessageButton'
import { Button } from '@/components/ui/button'
import type { Person, TeamAgent } from '@/lib/api'
import { agentStatus, ago, firstName, ownerName, presenceOf, useEveryone, useTeamAgents } from '@/lib/agents'
import { cn } from '@/lib/utils'

type Filter = 'all' | 'online'

/** The people of the team, each with the agents of theirs the caller may see. */
export function TeamPage() {
  const { me } = useAuth()
  const people = useEveryone()
  const agents = useTeamAgents()
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const user = me?.user.id ?? ''

  const q = query.trim().toLowerCase()
  const matches = (x: { name: string; handle: string }) =>
    !q || x.name.toLowerCase().includes(q) || x.handle.toLowerCase().includes(q)
  const groups = (people.data ?? [])
    .map((p) => {
      const theirs = (agents.data ?? []).filter((a) => a.owner_id === p.id)
      const shown = theirs.filter((a) => (filter === 'all' || a.session?.online) && (matches(a) || matches(p)))
      return { person: p, agents: shown, visible: filter === 'all' ? matches(p) || shown.length > 0 : shown.length > 0 }
    })
    .filter((g) => g.visible)
    .sort((a, b) => (a.person.id === user ? -1 : b.person.id === user ? 1 : 0))
  const online = agents.data?.filter((a) => a.session?.online).length ?? 0

  return (
    <div className="mx-auto max-w-[760px] px-4 py-6 sm:px-6 sm:py-8">
      <h1 className="text-2xl font-semibold">Team</h1>
      <p className="mt-1 text-muted-foreground">
        Everyone in {me?.tenant.name} and the agents they share with the team.
        {agents.data && ` ${online} ${online === 1 ? 'agent' : 'agents'} online.`}
      </p>
      <div className="mt-6 flex flex-wrap items-center gap-3">
        <label className="flex h-9 min-w-60 flex-1 items-center gap-2 rounded-md bg-hover px-3 text-faint focus-within:ring-2 focus-within:ring-ring">
          <Search className="size-4" aria-hidden />
          <input
            type="search"
            aria-label="Search the team"
            placeholder="Search people and agents"
            className="min-w-0 flex-1 bg-transparent text-foreground outline-none placeholder:text-faint"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
        <div role="group" aria-label="Show" className="flex gap-0.5 rounded-[10px] bg-hover p-[3px]">
          {(['all', 'online'] as const).map((f) => (
            <button
              key={f}
              type="button"
              aria-pressed={filter === f}
              className={cn(
                'h-7 rounded-[7px] px-3 text-[13px] font-medium text-muted-foreground',
                filter === f && 'bg-background text-foreground shadow-xs',
              )}
              onClick={() => setFilter(f)}
            >
              {f === 'all' ? 'Everyone' : 'Online'}
            </button>
          ))}
        </div>
      </div>
      {people.isPending && (
        <p role="status" className="mt-6 text-muted-foreground">
          Loading…
        </p>
      )}
      {people.isError && (
        <div className="mt-6 space-y-3">
          <p role="alert">{people.error.message}</p>
          <Button variant="outline" onClick={() => void people.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {people.data && groups.length === 0 && (
        <p className="mt-6 text-muted-foreground">{q ? 'Nobody matches that.' : 'Nobody is online.'}</p>
      )}
      {groups.length > 0 && (
        <ul aria-label="People" className="mt-6 divide-y rounded-xl border">
          {groups.map(({ person, agents: theirs }) => (
            <li key={person.id} className="px-4 py-3">
              <PersonRow person={person} me={person.id === user} />
              {theirs.length > 0 && (
                <ul aria-label={`Agents of ${person.name || person.handle}`} className="mt-1 ml-12 space-y-1">
                  {theirs.map((a) => (
                    <li key={a.id}>
                      <AgentRow agent={a} people={people.data} />
                    </li>
                  ))}
                </ul>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function PersonRow({ person, me }: { person: Person; me: boolean }) {
  const name = person.name || person.handle
  return (
    <div className="flex items-center gap-3 py-1">
      <Avatar user={person.id} name={name} size={36} />
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium">
          {name} <span className="font-normal text-muted-foreground">@{person.handle}</span>
        </p>
        <p className="truncate text-[13px] text-muted-foreground">
          {me ? 'You' : <>Seen {ago(person.last_seen_at)}</>}
        </p>
      </div>
      {!me && <MessageButton to={{ user_id: person.id }} name={name} />}
    </div>
  )
}

function AgentRow({ agent, people }: { agent: TeamAgent; people?: Person[] }) {
  const name = agent.name || agent.handle
  const owner = ownerName(agent, people)
  const status = agentStatus(agent, owner)
  return (
    <div className="flex items-center gap-3 py-1">
      <Avatar user={agent.owner_id} name={name} kind="agent" size={28} presence={presenceOf(agent)} />
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2">
          <span className="truncate font-medium">{name}</span>
          <AgentBadge user={agent.owner_id} owner={firstName(owner)} mine={agent.mine} />
        </p>
        <p
          className={cn(
            'truncate text-[13px] text-muted-foreground',
            status.tone === 'online' && 'text-online',
            status.tone === 'attention' && 'text-attention',
          )}
        >
          {status.text}
        </p>
      </div>
      {agent.mine ? (
        <Button asChild variant="outline" size="sm">
          <Link to={`/agents/${agent.id}`} aria-label={`Open ${name}`}>
            Open
          </Link>
        </Button>
      ) : (
        <MessageButton to={{ workspace_id: agent.id }} name={name} />
      )}
    </div>
  )
}
