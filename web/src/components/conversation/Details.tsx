import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AgentBadge, Avatar } from '@/components/Avatar'
import { MessageButton } from '@/components/MessageButton'
import { Button } from '@/components/ui/button'
import { fetchContext, fetchEveryMember, type Person, type Room, type RoomMember, type TeamAgent } from '@/lib/api'
import {
  agentStatus,
  ago,
  firstName,
  ownerName,
  presenceOf,
  useEveryone,
  useTeamAgents,
  type Status,
} from '@/lib/agents'
import { contextKeys } from '@/lib/context'
import { Permission } from '@/lib/permissions'
import { headcount, nameOf, pathOf, roomKeys, titleOf } from '@/lib/rooms'
import type { Subject } from '@/lib/subject'
import { cn } from '@/lib/utils'

/** Who is in a conversation, or who it is with: beside it on a wide screen, over it on a narrow one. */
export function Details({ room, subject }: { room: Room; subject: Subject }) {
  return (
    <aside
      aria-label="Details"
      className="fixed inset-y-0 right-0 z-30 flex w-full flex-col overflow-y-auto border-l bg-panel shadow-overlay [--ring:var(--bg-panel)] sm:w-[340px] xl:static xl:z-auto xl:shrink-0 xl:shadow-none"
    >
      {subject.kind === 'agent' ? (
        <AgentDetails subject={subject} />
      ) : subject.kind === 'person' ? (
        <PersonDetails subject={subject} />
      ) : (
        <Members room={room} />
      )}
    </aside>
  )
}

function Close() {
  return (
    <Button asChild variant="ghost" size="icon" className="absolute top-2.5 right-2.5">
      <Link to="?" aria-label="Close details">
        <X aria-hidden />
      </Link>
    </Button>
  )
}

function Top({
  lead,
  title,
  badge,
  status,
  children,
}: {
  lead: ReactNode
  title: string
  badge?: ReactNode
  status?: Status
  children?: ReactNode
}) {
  return (
    <div className="relative border-b px-5 pt-7 pb-5 text-center">
      <Close />
      <div className="mb-3 flex justify-center">{lead}</div>
      <h2 className="text-[19px] font-semibold break-words">{title}</h2>
      {badge && <div className="mt-1.5 flex justify-center">{badge}</div>}
      {status && <StatusText status={status} className="mt-1" />}
      {children && <div className="mt-3 flex justify-center">{children}</div>}
    </div>
  )
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="border-b px-5 py-3.5">
      <h3 className="mb-2 text-xs font-semibold tracking-[.04em] text-faint uppercase">{title}</h3>
      {children}
    </section>
  )
}

function StatusText({ status, className }: { status: Status; className?: string }) {
  return (
    <p
      className={cn(
        'text-[13px] text-muted-foreground',
        status.tone === 'online' && 'text-online',
        status.tone === 'attention' && 'text-attention',
        className,
      )}
    >
      {status.text}
    </p>
  )
}

/** A room, a group or a direct message between agents: everyone in it, each person with their agents. */
function Members({ room }: { room: Room }) {
  const { me, can } = useAuth()
  const members = useQuery({ queryKey: roomKeys.everyMember(room.id), queryFn: () => fetchEveryMember(room.id) })
  const agents = useTeamAgents()
  const people = useEveryone()
  const all = members.data ?? []
  const humans = all.filter((m) => m.kind === 'person')
  // An agent whose owner is not in the room, as in a direct message with someone else's agent.
  const alone = all.filter((m) => m.kind === 'agent' && !humans.some((p) => p.user_id === m.user_id))
  const status = room.kind === 'room' ? [room.topic, headcount(room)].filter(Boolean).join(' · ') : undefined
  const user = me?.user.id ?? ''

  return (
    <>
      <Top
        lead={<Avatar user="" name="" kind="room" size={64} />}
        title={room.kind === 'room' ? `#${room.slug}` : titleOf(room)}
        status={status ? { text: status } : undefined}
      />
      <Part title="Members">
        {members.isError && <p className="text-sm text-muted-foreground">{members.error.message}</p>}
        <ul className="space-y-0.5">
          {[...humans, ...alone].map((m) => (
            <li key={m.id}>
              {m.kind === 'person' ? (
                <PersonRow member={m} me={m.user_id === user} />
              ) : (
                <AgentRow member={m} agent={agents.data?.find((a) => a.id === m.workspace_id)} people={people.data} />
              )}
              <ul>
                {m.kind === 'person' &&
                  all
                    .filter((a) => a.kind === 'agent' && a.user_id === m.user_id)
                    .map((a) => (
                      <li key={a.id} className="pl-[22px]">
                        <AgentRow
                          member={a}
                          agent={agents.data?.find((x) => x.id === a.workspace_id)}
                          people={people.data}
                          small
                        />
                      </li>
                    ))}
              </ul>
            </li>
          ))}
        </ul>
      </Part>
      {room.kind === 'room' && can(Permission.RoomWrite) && room.actions.includes('manage') && (
        <div className="px-5 py-3.5">
          <Button asChild variant="outline" className="w-full">
            <Link to={`${pathOf(room)}/settings`}>Invite</Link>
          </Button>
        </div>
      )}
    </>
  )
}

function PersonRow({ member, me }: { member: RoomMember; me: boolean }) {
  return (
    <div className="flex min-h-9 items-center gap-2.5 py-1">
      <Avatar user={member.user_id} name={nameOf(member)} size={28} />
      <span className="min-w-0 flex-1 truncate text-sm">
        {nameOf(member)}
        {me && <span className="text-faint"> (you)</span>}
      </span>
    </div>
  )
}

function AgentRow({
  member,
  agent,
  people,
  small,
}: {
  member: Pick<RoomMember, 'user_id' | 'workspace_id' | 'handle' | 'name'>
  agent?: TeamAgent
  people?: Person[]
  small?: boolean
}) {
  const status = agent ? agentStatus(agent, ownerName(agent, people)) : { text: `@${member.handle}` }
  const off = !agent?.session?.online
  return (
    <div className={cn('flex min-h-9 items-center gap-2.5 py-1', off && 'opacity-60')}>
      <Avatar
        user={member.user_id}
        name={nameOf(member)}
        kind="agent"
        size={small ? 24 : 28}
        presence={agent && presenceOf(agent)}
      />
      <span className="min-w-0 flex-1">
        {agent?.mine && member.workspace_id ? (
          <Link to={`/agents/${member.workspace_id}`} className="block truncate text-sm hover:underline">
            {nameOf(member)}
          </Link>
        ) : (
          <span className="block truncate text-sm">{nameOf(member)}</span>
        )}
        <StatusText status={status} className="truncate text-xs" />
      </span>
    </div>
  )
}

/** A direct message with an agent: what it does, what it says about itself and whose it is. */
function AgentDetails({ subject }: { subject: Extract<Subject, { kind: 'agent' }> }) {
  const { member, agent, mine, owner } = subject
  const id = member.workspace_id ?? ''
  const of = { kind: 'workspaces' as const, id }
  // Whoever shares a room with an agent may read its public section; anyone else gets nothing.
  const doc = useQuery({
    queryKey: contextKeys.document(of),
    queryFn: () => fetchContext(of),
    enabled: !!id,
    retry: false,
  })
  const notes = doc.data?.sections.find((s) => s.section === 'public')
  const people = useEveryone()
  const person = people.data?.find((p) => p.id === member.user_id)
  const about = agent?.description.trim()

  return (
    <>
      <Top
        lead={
          <Avatar
            user={member.user_id}
            name={nameOf(member)}
            kind="agent"
            size={72}
            presence={agent && presenceOf(agent)}
          />
        }
        title={nameOf(member)}
        badge={<AgentBadge user={member.user_id} owner={owner} mine={mine} />}
        status={agent ? agentStatus(agent, owner) : { text: `@${member.handle}` }}
      >
        {mine && (
          <Button asChild variant="outline" size="sm">
            <Link to={`/agents/${id}/settings`}>Settings</Link>
          </Button>
        )}
      </Top>
      <Part title="What it does">
        <p className="text-sm">{about || <span className="text-muted-foreground">It does not say.</span>}</p>
      </Part>
      {notes?.body && (
        <Part title="Notes">
          <p className="text-sm break-words whitespace-pre-wrap">{notes.body}</p>
          {notes.created_at && (
            <p className="mt-1 text-xs text-faint">
              Written by {notes.author ? nameOf(notes.author) : nameOf(member)} · {ago(notes.created_at)}
            </p>
          )}
        </Part>
      )}
      {!mine && (
        <Part title="Owner">
          <div className="flex items-center gap-2.5">
            <Avatar user={member.user_id} name={nameOf(person) || owner} size={28} />
            <span className="min-w-0 flex-1 truncate text-sm">{person ? nameOf(person) : owner}</span>
            <MessageButton to={{ user_id: member.user_id }} name={person ? nameOf(person) : owner} />
          </div>
        </Part>
      )}
    </>
  )
}

/** A direct message with a person: when they were last here, and the agents of theirs the team may see. */
function PersonDetails({ subject }: { subject: Extract<Subject, { kind: 'person' }> }) {
  const { member, person } = subject
  const agents = useTeamAgents()
  const people = useEveryone()
  const theirs = agents.data?.filter((a) => a.owner_id === member.user_id) ?? []
  const name = nameOf(member)

  return (
    <>
      <Top
        lead={<Avatar user={member.user_id} name={name} size={72} />}
        title={name}
        status={person ? { text: `Seen ${ago(person.last_seen_at)}` } : undefined}
      />
      <Part title={`${firstName(name)}’s agents`}>
        {theirs.length === 0 ? (
          <p className="text-sm text-muted-foreground">None the team can see.</p>
        ) : (
          <ul className="space-y-0.5">
            {theirs.map((a) => (
              <li key={a.id} className="flex items-center gap-2">
                <div className="min-w-0 flex-1">
                  <AgentRow
                    member={{ user_id: a.owner_id, workspace_id: a.id, handle: a.handle, name: a.name }}
                    agent={a}
                    people={people.data}
                  />
                </div>
                <MessageButton to={{ workspace_id: a.id }} name={a.name || a.handle} />
              </li>
            ))}
          </ul>
        )}
      </Part>
    </>
  )
}
