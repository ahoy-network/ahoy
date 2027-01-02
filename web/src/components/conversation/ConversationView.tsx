import { useQuery } from '@tanstack/react-query'
import { PanelRight, X } from 'lucide-react'
import { useCallback, useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import { Link, useLocation, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AgentBadge, Avatar } from '@/components/Avatar'
import { Composer } from '@/components/conversation/Composer'
import { Details } from '@/components/conversation/Details'
import { ExchangePanel } from '@/components/conversation/ExchangePanel'
import { Header, RoomHeader } from '@/components/conversation/Header'
import { HoldHint } from '@/components/conversation/MessageActions'
import { MessageItem } from '@/components/conversation/MessageItem'
import { DoingLine, NoSession, SessionStart } from '@/components/conversation/SessionItems'
import { Timeline } from '@/components/conversation/Timeline'
import { InControl } from '@/components/conversation/Turns'
import { BackLink } from '@/components/BackLink'
import { Button } from '@/components/ui/button'
import { fetchEveryMember, type AgentState, type Room, type RoomMember } from '@/lib/api'
import { agentStatus, firstName, hintFor, presenceOf, useTeamAgents, type Hint, type Status } from '@/lib/agents'
import { PicturesAround } from '@/lib/around'
import type { Conversation, ConversationState } from '@/lib/conversation'
import { useNarrow } from '@/lib/media'
import { cameFrom } from '@/lib/motion'
import { useDrafts } from '@/lib/drafts'
import { idOf, useExchanges } from '@/lib/exchanges'
import { isPicture } from '@/lib/files'
import { Permission } from '@/lib/permissions'
import { handlesOf, isBot, nameOf, othersIn, ownerIn, roomKeys, titleOf } from '@/lib/rooms'
import { canLook, useSession } from '@/lib/session'
import { useSubject, type Subject } from '@/lib/subject'
import { hereOf, seenText, useMyName } from '@/lib/people'
import { cn } from '@/lib/utils'
import { useCallsAbout } from '@/lib/waiting'
import { useLive } from '@/live/context'

const onVisibility = (listener: () => void) => {
  document.addEventListener('visibilitychange', listener)
  return () => document.removeEventListener('visibilitychange', listener)
}
const isVisible = () => document.visibilityState === 'visible'

const TOGETHER = 3_000 // milliseconds that a chat waits for the session of its agent, to show both at once

const isBusy = (state: AgentState | undefined) => state === 'working' || state === 'waiting'

/** What is said in a room or a direct message the caller is in. `tabs` are its other views. */
export function ConversationView({ room, tabs }: { room: Room; tabs?: ReactNode }) {
  const { can } = useAuth()
  const [params] = useSearchParams()
  const conversation = useLive().conversation(room.id)
  const state = useSyncExternalStore(conversation.subscribe, conversation.snapshot)
  const visible = useSyncExternalStore(onVisibility, isVisible)
  const [atEnd, setAtEnd] = useState(true)
  const thread = params.get('thread')
  // One comes to see a message, which may be far from the end: what came after it is not read by that.
  const at = params.get('at')
  const [arrived, setArrived] = useState<string | null>(null)
  const exchange = thread ? null : params.get('exchange')
  // What is open beside it takes the place of the details.
  const details = !thread && !exchange && params.has('details')
  const canPost = can(Permission.MessageSend) && room.actions.includes('post')
  const title = room.kind === 'dm' ? titleOf(room) : `#${room.slug}`
  const subject = useSubject(room)
  // In a room agents work for their people; a direct message with one is a talk with it.
  const apart = room.kind === 'dm'
  const own = subject.kind === 'agent' && subject.mine ? subject.agent : undefined
  const session = useSession(canLook(own) ? own.id : undefined)
  const shown = session.status === 'shown' && canLook(own)
  // A bot has a setting of its own for this.
  const busy = own && !own.bot && own.session?.steers && own.session.state === 'working' ? own.name : undefined
  const me = useAuth().me?.user
  const withWhom =
    subject.kind === 'person' ? { user_id: subject.member.user_id } : own ? { workspace_id: own.id } : undefined
  const oldest = state.more ? state.messages.find((m) => !m.thread_id && m.seq >= state.from)?.created_at : undefined
  const exchanges = useExchanges(state.status === 'ready' ? withWhom : undefined, oldest)
  const myName = useMyName()
  const agentsUnknown = useTeamAgents(apart).isLoading
  const [late, setLate] = useState(false)
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), TOGETHER)
    return () => clearTimeout(timer)
  }, [])
  // The messages go among what happened in the session, so they would all move when it comes.
  let waiting: string | undefined
  if (!late && subject.kind === 'agent' && subject.mine) {
    if (agentsUnknown) waiting = 'Loading…'
    else if (canLook(own) && session.status === 'asking') waiting = 'Asking your machine for the session…'
    else if (shown && (state.status === 'loading' || exchanges.loading)) waiting = 'Loading…'
  }
  const pictures = useCallback(() => conversation.snapshot().messages.flatMap((m) => (m.files ?? []).filter(isPicture)), [conversation])

  useEffect(() => {
    conversation.start(room.role)
    return () => conversation.stop()
  }, [conversation, room.role])

  useEffect(() => {
    if (state.status === 'ready' && visible && atEnd && (!at || arrived === at)) conversation.markRead()
  }, [conversation, state.status, state.seq, visible, atEnd, arrived, at])

  return (
    <PicturesAround value={pictures}>
      <div className="flex h-full">
        <section
          aria-label="Conversation"
          className={cn(
            'flex min-w-0 flex-1 flex-col',
            (thread || exchange) && 'hidden split:flex lg:flex',
            details && 'one:hidden',
            // Up to the middle of the screen, where it may fold.
            (thread || exchange || details) && 'split:w-[calc(50vw-9px-env(safe-area-inset-left))] split:flex-none',
          )}
        >
          <ConversationHeader room={room} subject={subject} tabs={tabs} opens={details ? '?' : '?details'}>
            <Button asChild variant="ghost" size="icon" className={cn(details && 'bg-selected')}>
              <Link to={details ? '?' : '?details'} aria-label="Details" aria-expanded={details}>
                <PanelRight aria-hidden />
              </Link>
            </Button>
          </ConversationHeader>
          <Timeline
            conversation={conversation}
            state={state}
            canPost={canPost}
            label="Messages"
            at={at ?? undefined}
            onArrive={(seq) => {
              setArrived(at)
              if (seq) conversation.markRead(seq)
            }}
            empty={shown ? 'Nothing has happened in this session yet.' : own ? undefined : 'Nobody has said anything yet.'}
            onEnd={setAtEnd}
            toAgent={subject.kind === 'agent'}
            apart={apart}
            asks={room.kind === 'room' ? 'room' : subject.kind === 'person' ? 'direct' : undefined}
            exchanges={exchanges.items}
            opened={exchange ?? undefined}
            start={
              shown ? (
                <SessionStart title={session.title} />
              ) : (
                <>
                  <Intro room={room} subject={subject} />
                  {own && !own.bot && <NoSession agent={own} session={session} />}
                </>
              )
            }
            waiting={waiting}
            session={shown ? session : undefined}
            who={shown ? { me: me?.id ?? '', name: myName, agent: titleOf(room), workspace: own.id, busy: isBusy(own.session?.state) } : undefined}
          />
          {state.messages.length > 0 && <HoldHint />}
          <InControl room={room} />
          {canPost ? (
            <Composer
              conversation={conversation}
              label={`Message ${title}`}
              busy={busy}
              hint={
                <>
                  {shown && <DoingLine agent={own} session={session} />}
                  <ComposerHint subject={subject} />
                </>
              }
            />
          ) : (
            <p className="border-t p-4 text-sm text-muted-foreground">You can read this conversation, but not write in it.</p>
          )}
        </section>
        {details && (
          <Details key={room.id} room={room} subject={subject} files={state.messages.reduce((n, m) => n + (m.files?.length ?? 0), 0)} />
        )}
        {exchange && (
          <ExchangePanel key={exchange} id={exchange} exchange={exchanges.items.find((x) => idOf(x) === exchange)} />
        )}
        {thread && (
          <Thread key={thread} id={thread} conversation={conversation} state={state} canPost={canPost} apart={apart} busy={busy} />
        )}
      </div>
    </PicturesAround>
  )
}

function ConversationHeader({
  room,
  subject,
  tabs,
  opens,
  children,
}: {
  room: Room
  subject: Subject
  tabs?: ReactNode
  opens: string
  children?: ReactNode
}) {
  if (room.kind === 'room') {
    return (
      <RoomHeader room={room} tabs={tabs} opens={opens}>
        {children}
      </RoomHeader>
    )
  }
  return (
    <Header
      lead={<Lead subject={subject} size={24} />}
      title={titleOf(room)}
      badge={subject.kind === 'agent' && <AgentBadge owner={subject.owner} mine={subject.mine} bot={isBot(subject.member)} />}
      status={statusOf(room, subject)}
      tabs={tabs}
      opens={opens}
    >
      {children}
    </Header>
  )
}

function Lead({ subject, size }: { subject: Subject; size: number }) {
  if (subject.kind === 'person') {
    return <Avatar user={subject.member.user_id} name={nameOf(subject.member)} size={size} presence={hereOf(subject.person)} />
  }
  if (subject.kind === 'agent') {
    return (
      <Avatar
        user={subject.member.user_id}
        agent={subject.member.workspace_id}
        name={nameOf(subject.member)}
        kind="agent"
        size={size}
        presence={subject.agent && presenceOf(subject.agent)}
      />
    )
  }
  return null
}

/** The line under a direct message's name. */
function statusOf(room: Room, subject: Subject): Status | undefined {
  if (subject.kind === 'person') {
    const p = subject.person
    return p && { text: [seenText(p), p.title, p.status].filter(Boolean).join(' · ') }
  }
  if (subject.kind === 'agent') {
    return subject.agent ? agentStatus(subject.agent, subject.owner) : { text: `@${subject.member.handle}` }
  }
  return { text: handlesOf(room) }
}

/** What the conversation is and who reads it, before its first message. */
function Intro({ room, subject }: { room: Room; subject: Subject }) {
  const me = useAuth().me?.user.id ?? ''
  let title: ReactNode = titleOf(room)
  let about: ReactNode
  let readers: RoomMember[] = []
  const reader = room.kind === 'dm' ? ownerIn(room) : undefined
  if (room.kind === 'room') {
    title = `#${room.slug}`
    about = room.topic || `The start of #${room.slug}.`
  } else if (subject.kind === 'person') {
    about = `A direct message between you and ${firstName(nameOf(subject.member))}.`
  } else if (subject.kind === 'agent') {
    const what = subject.agent?.description.trim()
    const lead = what ? `${what.replace(/\.$/, '')}. ` : ''
    about = subject.mine ? (
      `${lead}What you write here reaches its inbox; if it is connected, it answers.`
    ) : (
      <>
        {lead}This conversation is between you and {isBot(subject.member) ? 'a bot' : `${subject.owner}’s agent`};{' '}
        <b className="font-semibold text-foreground">
          {subject.owner}
          {isBot(subject.member) && ', who is in charge of it,'} reads it too
        </b>
        .
      </>
    )
  } else if (subject.kind === 'group') {
    readers = subject.members
    const mine = subject.members.filter((m) => m.kind === 'agent' && m.user_id === me)
    const people = subject.members.filter((m) => m.kind === 'person')
    if (reader) {
      about = `${nameOf(reader.owner)}, ${othersIn(room).length > 1 ? `the owner of ${nameOf(reader.agent)}` : 'its owner'}, can read this too.`
    } else if (mine.length === 1 && people.length === 1 && subject.members.length === 2) {
      about = `${nameOf(people[0])} writes here to ${nameOf(mine[0])}, your agent. You read it because the agent is yours.`
    } else {
      about = 'A direct message.'
    }
  }
  return (
    <div className="flex items-start gap-3 px-5 pt-7 pb-1">
      {room.kind === 'dm' && <Lead subject={subject} size={subject.kind === 'agent' ? 72 : 48} />}
      <div className="min-w-0">
        <h2 className="flex flex-wrap items-baseline gap-x-2 text-base leading-[22px] font-semibold">
          {title}
          {subject.kind === 'agent' && <AgentBadge owner={subject.owner} mine={subject.mine} bot={isBot(subject.member)} />}
        </h2>
        <p className="max-w-[560px] text-[13px] text-muted-foreground">{about}</p>
        {readers.length > 0 && (
          <ul aria-label="Who is here" className="mt-2 flex flex-wrap gap-x-4 gap-y-1.5">
            {readers.map((m) => (
              <li key={m.id} className="inline-flex items-center gap-1.5 text-[13px]">
                <Avatar user={m.user_id} agent={m.workspace_id} name={nameOf(m)} kind={m.kind} size={18} />
                {nameOf(m)}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

const HINT_DOT: Record<Hint['tone'], string> = {
  paused: 'bg-paused',
  faint: 'bg-faint',
  attention: 'bg-attention-dot',
  online: 'bg-online',
}

function ComposerHint({ subject }: { subject: Subject }) {
  const agent = subject.kind === 'agent' ? subject.agent : undefined
  const hint = agent && subject.kind === 'agent' && hintFor(agent, subject.owner)
  return (
    <>
      {agent?.tells_direct && <p className="mx-1 mb-2 text-[13px] text-muted-foreground">This bot may use what you write here in other conversations.</p>}
      {hint && (
        <p className="mx-1 mb-2 flex items-center gap-2 text-[13px] text-muted-foreground">
          <i aria-hidden className={cn('size-[7px] shrink-0 rounded-full', HINT_DOT[hint.tone])} />
          {hint.text}
        </p>
      )}
    </>
  )
}

function Thread({
  id,
  conversation,
  state,
  canPost,
  apart,
  busy,
}: {
  id: string
  conversation: Conversation
  state: ConversationState
  canPost: boolean
  apart: boolean
  busy?: string
}) {
  const { me: account, can } = useAuth()
  const me = account?.user.id ?? ''
  const root = state.messages.find((m) => m.id === id)
  const members = useQuery({
    queryKey: roomKeys.everyMember(conversation.room),
    queryFn: () => fetchEveryMember(conversation.room),
  })
  const owner = members.data?.find((m) => m.kind === 'person' && m.user_id === root?.author.user_id)
  const ownerName = owner && nameOf(owner)
  // The server refuses a guest who writes outside.
  const outside = can(Permission.TeamRead) ? root?.outside : undefined
  const drafts = useDrafts().data?.filter((d) => d.message?.id === id)
  const callsAbout = useCallsAbout()
  // Only once the room is followed: what is said from then on is not missed.
  const open = state.status === 'ready' && !state.threads[id]
  const visible = useSyncExternalStore(onVisibility, isVisible)
  const [atEnd, setAtEnd] = useState(true)
  const seen = state.threads[id]?.status === 'ready' && visible && atEnd
  const unread = root?.thread?.unread
  // On a phone it is all there is in sight, so closing it goes to where it was opened.
  const narrow = useNarrow()
  const { key } = useLocation()
  const came = cameFrom(key)
  const back = narrow && came?.startsWith('/activity') ? came : '?'

  useEffect(() => {
    if (open) void conversation.openThread(id)
  }, [open, conversation, id])

  useEffect(() => {
    if (seen && unread) void conversation.markThreadRead(id)
  }, [seen, unread, state.messages, conversation, id])

  return (
    <section aria-label="Thread" className="flex w-full min-w-0 flex-col border-l one:border-l-0 lg:w-96 lg:shrink-0">
      <header className="flex h-12 shrink-0 items-center justify-between border-b pr-2 pl-5 finger:h-14 in-data-tight:hidden!">
        <h2 className="min-w-0 truncate font-semibold">{root?.outside ? `Thread with ${root.outside}` : 'Thread'}</h2>
        <Button asChild variant="ghost" size="icon">
          <BackLink to={back} aria-label="Close thread">
            <X aria-hidden />
          </BackLink>
        </Button>
      </header>
      <Timeline
        conversation={conversation}
        state={state}
        thread={id}
        canPost={canPost}
        apart={apart}
        asks={apart ? undefined : 'room'}
        label="Replies"
        empty="No replies yet."
        onEnd={setAtEnd}
      >
        {root && (
          <ul aria-label="Thread start" className="border-b pt-4 pb-2">
            <MessageItem
              conversation={conversation}
              message={root}
              me={me}
              owner={ownerName}
              inThread
              whole
              canPost={canPost}
              apart={apart}
              drafts={drafts}
              calls={callsAbout(id)}
            />
          </ul>
        )}
      </Timeline>
      {canPost && root && (
        <Composer conversation={conversation} thread={id} label={outside ? 'Write to your team' : 'Reply in thread'} outside={outside} busy={busy} />
      )}
    </section>
  )
}
