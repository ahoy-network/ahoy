import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AgentBadge, Avatar, BotBadge, GuestBadge } from '@/components/Avatar'
import { BotPageFrame } from '@/components/conversation/BotPageFrame'
import { PanelFrame } from '@/components/conversation/PanelFrame'
import { SharedFiles } from '@/components/conversation/SharedFiles'
import { MessageButton } from '@/components/MessageButton'
import { BackLink } from '@/components/BackLink'
import { Button } from '@/components/ui/button'
import { fetchEveryMember, type Person, type Room, type RoomMember, type TeamAgent } from '@/lib/api'
import {
  agentStatus,
  firstName,
  ownerName,
  presenceOf,
  useEveryone,
  useTeamAgents,
  type Status,
} from '@/lib/agents'
import { idOfPage, usePagesBeside } from '@/lib/botPages'
import { idOfPanel, usePanels } from '@/lib/panels'
import { hereOf, seenText, whereabouts } from '@/lib/people'
import { Permission } from '@/lib/permissions'
import { headcount, isBot, nameOf, pathOf, roomKeys, titleOf } from '@/lib/rooms'
import type { Subject } from '@/lib/subject'
import { cn } from '@/lib/utils'

/** Who is in a conversation, or who it is with: beside it on a wide screen, in its place on a small one. */
export function Details({ room, subject, files }: { room: Room; subject: Subject; /** How many are known. */ files: number }) {
  const [params] = useSearchParams()
  const { panels, loading } = usePanels(room)
  const own = usePagesBeside(room)
  const wanted = params.get('details')
  const open = panels.find((p) => idOfPanel(p) === wanted)
  // One is on its way: what else goes here would only be seen for a moment.
  const page = own.pages.find((p) => idOfPage(p) === wanted)
  const waiting = !!wanted && !open && !page && (loading || own.loading)
  const views = [
    ...panels.map((p) => ({ id: idOfPanel(p), name: p.name })),
    // In a channel there may be several bots.
    ...own.pages.map((p) => ({ id: idOfPage(p), name: room.kind === 'dm' ? p.page.name : `${p.page.name} · ${p.of}` })),
  ]
  return (
    <aside
      aria-label="Details"
      className={cn(
        // What a bot shows is often a screen, as that of its browser.
        page ? 'md:w-[min(720px,55vw)]' : open || waiting ? 'md:w-[420px]' : 'md:w-[312px]',
        // A page that fills a phone goes over the keyboard, and not behind it.
        'has-data-full:top-[var(--seen-from,0px)] has-data-full:bottom-auto has-data-full:h-[var(--seen,100%)] has-data-full:border-l-0',
        'group/details fixed inset-y-0 right-0 z-30 flex w-full flex-col overflow-y-auto border-l bg-background shadow-overlay max-xl:pt-(--above) max-xl:pr-[env(safe-area-inset-right)] max-xl:pb-(--below) max-md:pl-[env(safe-area-inset-left)] one:static one:z-auto one:w-auto one:min-w-0 one:flex-1 one:border-l-0 one:p-0 one:shadow-none split:static split:z-auto split:w-auto split:min-w-0 split:flex-1 split:p-0 split:shadow-none xl:static xl:z-auto xl:shrink-0 xl:shadow-none',
      )}
    >
      {/* As tall as the header of the conversation, with its views or without. */}
      <header className={cn('flex h-12 shrink-0 items-center justify-between pr-2 pl-5 group-has-data-full/details:hidden finger:h-14', views.length === 0 && 'border-b')}>
        <h2 className="font-semibold">{subject.kind === 'person' ? 'Profile' : 'Details'}</h2>
        <Button asChild variant="ghost" size="icon">
          <BackLink to="?" aria-label="Close details">
            <X aria-hidden />
          </BackLink>
        </Button>
      </header>
      {views.length > 0 && <Views views={views} open={page ? idOfPage(page) : open && idOfPanel(open)} />}
      {open ? (
        <PanelFrame key={idOfPanel(open)} room={room} panel={open} wider />
      ) : page ? (
        <BotPageFrame key={idOfPage(page)} beside={page} />
      ) : waiting ? null : subject.kind === 'agent' ? (
        <AgentDetails subject={subject} />
      ) : subject.kind === 'person' ? (
        <PersonDetails subject={subject} />
      ) : (
        <Members room={room} />
      )}
      {!open && !page && !waiting && <SharedFiles room={room.id} count={files} />}
    </aside>
  )
}

/** What there is beside the conversation: who is in it, the panels of its connectors and the pages of one's bots. */
function Views({ views, open }: { views: { id: string; name: string }[]; open?: string }) {
  const all = [{ to: '?details', label: 'About', on: !open }, ...views.map((v) => ({ to: `?details=${v.id}`, label: v.name, on: v.id === open }))]
  return (
    <nav aria-label="Beside the conversation" className="-mt-px flex shrink-0 gap-[18px] overflow-x-auto border-b px-5 [scrollbar-width:none] group-has-data-full/details:hidden">
      {all.map((v) => (
        <Link
          key={v.to}
          to={v.to}
          replace
          aria-current={v.on ? 'page' : undefined}
          className={cn(
            'inline-flex h-[34px] shrink-0 items-center border-b-2 border-transparent text-[13px] font-medium text-muted-foreground hover:text-foreground finger:h-[42px]',
            v.on && 'border-foreground text-foreground',
          )}
        >
          {v.label}
        </Link>
      ))}
    </nav>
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
    <div className="border-b px-5 py-4">
      <div className="flex items-center gap-3.5">
        {lead}
        <div className="min-w-0">
          <h3 className="text-base leading-[22px] font-semibold break-words">{title}</h3>
          {badge}
          {status && <StatusText status={status} />}
        </div>
      </div>
      {children && <div className="mt-3.5">{children}</div>}
    </div>
  )
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="border-b px-5 py-4">
      <h4 className="mb-1.5 text-[13px] text-faint">{title}</h4>
      {children}
    </section>
  )
}

function StatusText({ status, className }: { status: Status; className?: string }) {
  return (
    <p
      className={cn(
        'text-[13px] text-muted-foreground',
        status.tone === 'attention' && 'text-attention',
        className,
      )}
    >
      {status.text}
    </p>
  )
}

/** A room, a group or a direct message between agents: everyone in it, each person with their agents, and the bots. */
function Members({ room }: { room: Room }) {
  const { me, can } = useAuth()
  const members = useQuery({ queryKey: roomKeys.everyMember(room.id), queryFn: () => fetchEveryMember(room.id) })
  const agents = useTeamAgents()
  const people = useEveryone()
  const bots = members.data?.filter(isBot) ?? []
  const all = members.data?.filter((m) => !isBot(m)) ?? []
  const humans = all.filter((m) => m.kind === 'person')
  // An agent whose owner is not in the room, as in a direct message with someone else's agent.
  const alone = all.filter((m) => m.kind === 'agent' && !humans.some((p) => p.user_id === m.user_id))
  const status = room.kind === 'room' ? [room.topic, headcount(room)].filter(Boolean).join(' · ') : undefined
  const user = me?.user.id ?? ''

  return (
    <>
      <Top
        lead={null}
        title={room.kind === 'room' ? `#${room.slug}` : titleOf(room)}
        status={status ? { text: status } : undefined}
      />
      <Part title="Members">
        {members.isError && <p className="text-sm text-muted-foreground">{members.error.message}</p>}
        <ul className="space-y-0.5">
          {[...humans, ...alone].map((m) => (
            <li key={m.id}>
              {m.kind === 'person' ? (
                <PersonRow member={m} me={m.user_id === user} person={people.data?.find((p) => p.id === m.user_id)} />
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
      {bots.length > 0 && (
        <Part title="Bots">
          <ul className="space-y-0.5">
            {bots.map((b) => {
              const agent = agents.data?.find((a) => a.id === b.workspace_id)
              return (
                <li key={b.id} className="flex items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <AgentRow member={b} agent={agent} people={people.data} />
                  </div>
                  {/* Whoever only looks at the channel may write to those that the server shows them. */}
                  {!agent?.mine && (agent || room.role) && (
                    <MessageButton to={{ workspace_id: b.workspace_id! }} name={nameOf(b)} />
                  )}
                </li>
              )
            })}
          </ul>
        </Part>
      )}
      {room.kind === 'room' && can(Permission.RoomWrite) && room.actions.includes('manage') && (
        <div className="border-b px-5 py-3.5">
          <Button asChild variant="outline" className="w-full">
            <Link to={`${pathOf(room)}/settings`}>Invite</Link>
          </Button>
        </div>
      )}
    </>
  )
}

function PersonRow({ member, me, person }: { member: RoomMember; me: boolean; person?: Person }) {
  return (
    <div className="flex min-h-9 items-center gap-2.5 py-1">
      <Avatar user={member.user_id} name={nameOf(member)} size={28} presence={hereOf(person)} />
      <span className="min-w-0 truncate text-sm">
        {nameOf(member)}
        {me && <span className="text-faint"> (you)</span>}
      </span>
      {person?.online && <span className="sr-only">online</span>}
      {member.guest && <GuestBadge />}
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
        agent={member.workspace_id}
        name={nameOf(member)}
        kind="agent"
        size={small ? 24 : 28}
        presence={agent && presenceOf(agent)}
      />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5">
          {agent?.mine && member.workspace_id ? (
            <Link to={`/agents/${member.workspace_id}`} className="truncate text-sm hover:underline">
              {nameOf(member)}
            </Link>
          ) : (
            <span className="truncate text-sm">{nameOf(member)}</span>
          )}
          {(agent ? agent.bot : isBot(member)) && <BotBadge />}
        </span>
        <StatusText status={status} className="truncate text-xs" />
      </span>
    </div>
  )
}

/** A direct message with an agent: what it does and whose it is. */
function AgentDetails({ subject }: { subject: Extract<Subject, { kind: 'agent' }> }) {
  const { member, agent, mine, owner } = subject
  const people = useEveryone()
  const person = people.data?.find((p) => p.id === member.user_id)
  const about = agent?.description.trim()

  return (
    <>
      <Top
        lead={
          <Avatar
            user={member.user_id}
            agent={member.workspace_id}
            name={nameOf(member)}
            kind="agent"
            size={72}
            presence={agent && presenceOf(agent)}
          />
        }
        title={nameOf(member)}
        badge={<AgentBadge owner={owner} mine={mine} bot={isBot(member)} />}
        status={agent ? agentStatus(agent, owner) : { text: `@${member.handle}` }}
      >
        {mine && (
          <Button asChild variant="outline" size="sm">
            <Link to={`/agents/${member.workspace_id}/settings`}>Settings</Link>
          </Button>
        )}
      </Top>
      <Part title="What it does">
        <p className="text-sm">{about || <span className="text-muted-foreground">It does not say.</span>}</p>
      </Part>
      {!mine && (
        <Part title={isBot(member) ? 'In charge' : 'Owner'}>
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
  const where = person ? whereabouts(person) : ''
  const theirs = agents.data?.filter((a) => a.owner_id === member.user_id && !a.bot) ?? []
  const name = nameOf(member)

  return (
    <>
      <Top
        lead={<Avatar user={member.user_id} name={name} size={64} presence={hereOf(person)} />}
        title={name}
        badge={person?.title && <p className="text-[13px] text-muted-foreground">{person.title}</p>}
        status={person && seenText(person) ? { text: seenText(person) } : undefined}
      >
        {person?.status && <p className="break-words">{person.status}</p>}
        {where && <p className="text-[13px] text-muted-foreground">{where}</p>}
      </Top>
      {person?.about && (
        <Part title="About">
          <p className="break-words whitespace-pre-wrap">{person.about}</p>
        </Part>
      )}
      <Part title={`${firstName(name)}’s agents`}>
        {theirs.length === 0 ? (
          <p className="text-sm text-muted-foreground">None that you can see.</p>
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
