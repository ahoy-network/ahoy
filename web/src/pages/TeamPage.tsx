import { Search } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar, GuestBadge } from '@/components/Avatar'
import { InviteButton } from '@/components/InviteDialog'
import { MessageButton } from '@/components/MessageButton'
import { Page } from '@/components/Page'
import { Button } from '@/components/ui/button'
import type { Person, TeamAgent } from '@/lib/api'
import { agentStatus, ago, ownerName, presenceOf, useEveryone, useTeamAgents } from '@/lib/agents'
import { cn } from '@/lib/utils'

type Filter = 'all' | 'online'

const COLUMNS = 'md:grid md:grid-cols-[minmax(0,5fr)_minmax(0,3fr)_minmax(0,7fr)_104px] md:gap-x-6'

/** The people of the server, each with the agents of theirs the caller may see. */
export function TeamPage() {
  const { me } = useAuth()
  const people = useEveryone()
  const everyAgent = useTeamAgents()
  const agents = { ...everyAgent, data: everyAgent.data?.filter((a) => !a.bot) } // bots are of the server
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const user = me?.user.id ?? ''

  const q = query.trim().toLowerCase()
  const matches = (x: { name: string; handle: string; title?: string }) =>
    !q || [x.name, x.handle, x.title].some((text) => text?.toLowerCase().includes(q))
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
    <Page title="People" about={agents.data && `${online} ${online === 1 ? 'agent' : 'agents'} online`} wide>
      <div className="flex flex-wrap items-center gap-2 border-b px-5 py-3">
        <label className="flex h-8 min-w-52 flex-1 items-center gap-2 rounded-md border border-input px-2.5 text-faint focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50 finger:h-10 sm:max-w-[360px]">
          <Search className="size-3.5" aria-hidden />
          <input
            type="search"
            aria-label="Search people and agents"
            placeholder="Search people and agents"
            className="min-w-0 flex-1 bg-transparent text-[13px] text-foreground outline-none placeholder:text-faint"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
        <div role="group" aria-label="Show" className="flex gap-1">
          {(['all', 'online'] as const).map((f) => (
            <button
              key={f}
              type="button"
              aria-pressed={filter === f}
              className={cn(
                'h-8 rounded-md px-2.5 text-[13px] font-medium text-muted-foreground hover:bg-hover finger:h-10',
                filter === f && 'bg-selected text-foreground hover:bg-selected',
              )}
              onClick={() => setFilter(f)}
            >
              {f === 'all' ? 'Everyone' : 'Online'}
            </button>
          ))}
        </div>
        <InviteButton className="ml-auto" />
      </div>
      {people.isPending && (
        <p role="status" className="p-5 text-muted-foreground">
          Loading…
        </p>
      )}
      {people.isError && (
        <div className="space-y-3 p-5">
          <p role="alert">{people.error.message}</p>
          <Button variant="outline" onClick={() => void people.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {people.data && groups.length === 0 && (
        <p className="p-5 text-muted-foreground">{q ? 'Nobody matches that.' : 'Nobody is online.'}</p>
      )}
      {groups.length > 0 && (
        <>
          <div aria-hidden className={cn('hidden h-8 items-center border-b px-5 text-xs font-medium text-faint', COLUMNS)}>
            <span>Name</span>
            <span>Last seen</span>
            <span>Agents</span>
          </div>
          <ul aria-label="People" className="divide-y border-b">
            {groups.map(({ person, agents: theirs }) => (
              <PersonRow key={person.id} person={person} me={person.id === user} agents={theirs} people={people.data} />
            ))}
          </ul>
        </>
      )}
    </Page>
  )
}

function PersonRow({ person, me, agents, people }: { person: Person; me: boolean; agents: TeamAgent[]; people?: Person[] }) {
  const name = person.name || person.handle
  return (
    <li className={cn('relative px-5 py-2.5', COLUMNS)}>
      <div className="flex min-h-8 min-w-0 items-center gap-2.5 self-start max-md:pr-24">
        <Avatar user={person.id} name={name} size={28} />
        <div className="min-w-0">
          <p className="truncate font-medium">
            {name} <span className="text-[13px] font-normal text-faint">@{person.handle}</span> {person.guest && <GuestBadge />}
          </p>
          {person.title && <p className="truncate text-[13px] text-muted-foreground">{person.title}</p>}
        </div>
      </div>
      <div className="min-w-0 text-[13px] text-muted-foreground max-md:pl-[38px] md:pt-1.5">
        <p>{me ? 'You' : <>Seen {ago(person.last_seen_at)}</>}</p>
        {person.status && <p className="truncate" title={person.status}>{person.status}</p>}
      </div>
      {agents.length > 0 ? (
        <ul aria-label={`Agents of ${name}`} className="min-w-0 max-md:mt-1 max-md:pl-[38px]">
          {agents.map((a) => (
            <li key={a.id}>
              <AgentRow agent={a} people={people} />
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-[13px] leading-8 text-faint max-md:hidden">None</p>
      )}
      <div className="flex h-8 items-center justify-end max-md:absolute max-md:top-2.5 max-md:right-5">
        {me ? (
          <Button asChild variant="outline" size="sm">
            <Link to="/me">Edit profile</Link>
          </Button>
        ) : (
          <MessageButton to={{ user_id: person.id }} name={name} />
        )}
      </div>
    </li>
  )
}

/** An agent of someone: its name goes to it. */
function AgentRow({ agent, people }: { agent: TeamAgent; people?: Person[] }) {
  const name = agent.name || agent.handle
  const status = agentStatus(agent, ownerName(agent, people))
  const to = 'truncate text-left text-[13px] font-medium underline-offset-4 hover:underline'
  return (
    <div className="flex min-h-8 items-center gap-2 finger:min-h-10">
      <Avatar user={agent.owner_id} agent={agent.id} name={name} kind="agent" size={20} presence={presenceOf(agent)} />
      <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2">
        {agent.mine ? (
          <Link to={`/agents/${agent.id}`} aria-label={`Open ${name}`} className={to}>
            {name}
          </Link>
        ) : (
          <MessageButton to={{ workspace_id: agent.id }} name={name} className={to}>
            {name}
          </MessageButton>
        )}
        <span
          className={cn('min-w-0 truncate text-[13px] text-muted-foreground', status.tone === 'attention' && 'text-attention')}
        >
          {status.text}
        </span>
      </div>
    </div>
  )
}
