import { PanelRight, X } from 'lucide-react'
import { useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AgentBadge, Avatar } from '@/components/Avatar'
import { Composer } from '@/components/conversation/Composer'
import { Details } from '@/components/conversation/Details'
import { Header, RoomHeader } from '@/components/conversation/Header'
import { MessageItem } from '@/components/conversation/MessageItem'
import { DoingLine, NoSession, SessionStart } from '@/components/conversation/SessionItems'
import { Timeline } from '@/components/conversation/Timeline'
import { Button } from '@/components/ui/button'
import type { AgentState, Room, RoomMember } from '@/lib/api'
import { agentStatus, ago, firstName, hintFor, presenceOf, type Hint, type Status } from '@/lib/agents'
import type { Conversation, ConversationState } from '@/lib/conversation'
import { Permission } from '@/lib/permissions'
import { handlesOf, nameOf, othersIn, ownerIn, titleOf } from '@/lib/rooms'
import { canLook, useSession } from '@/lib/session'
import { useSubject, type Subject } from '@/lib/subject'
import { cn } from '@/lib/utils'
import { useLive } from '@/live/context'

const onVisibility = (listener: () => void) => {
  document.addEventListener('visibilitychange', listener)
  return () => document.removeEventListener('visibilitychange', listener)
}
const isVisible = () => document.visibilityState === 'visible'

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
  // The thread takes the place of the details.
  const details = !thread && params.has('details')
  const canPost = can(Permission.MessageSend) && room.actions.includes('post')
  const title = room.kind === 'dm' ? titleOf(room) : `#${room.slug}`
  const subject = useSubject(room)
  const own = subject.kind === 'agent' && subject.mine ? subject.agent : undefined
  const session = useSession(canLook(own) ? own.id : undefined)
  const shown = session.status === 'shown' && canLook(own)
  const me = useAuth().me?.user

  useEffect(() => {
    conversation.start(room.role)
    return () => conversation.stop()
  }, [conversation, room.role])

  useEffect(() => {
    if (state.status === 'ready' && visible && atEnd) conversation.markRead()
  }, [conversation, state.status, state.seq, visible, atEnd])

  return (
    <div className="flex h-full">
      <section aria-label="Conversation" className={cn('flex min-w-0 flex-1 flex-col', thread && 'hidden lg:flex')}>
        <ConversationHeader room={room} subject={subject}>
          {tabs}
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
          empty={shown ? 'Nothing has happened in this session yet.' : own ? undefined : 'Nobody has said anything yet.'}
          onEnd={setAtEnd}
          toAgent={subject.kind === 'agent'}
          start={
            shown ? (
              <SessionStart title={session.title} />
            ) : (
              <>
                <Intro room={room} subject={subject} />
                {own && <NoSession agent={own} session={session} />}
              </>
            )
          }
          session={shown ? session : undefined}
          who={shown ? { me: me?.id ?? '', name: me?.name || 'You', agent: titleOf(room), busy: isBusy(own.session?.state) } : undefined}
        />
        {canPost ? (
          <Composer conversation={conversation} label={`Message ${title}`} hint={
              <>
                {shown && <DoingLine agent={own} session={session} />}
                <ComposerHint subject={subject} />
              </>
            } />
        ) : (
          <p className="border-t p-4 text-sm text-muted-foreground">You can read this conversation, but not write in it.</p>
        )}
      </section>
      {details && <Details room={room} subject={subject} />}
      {thread && <Thread key={thread} id={thread} conversation={conversation} state={state} canPost={canPost} />}
    </div>
  )
}

function ConversationHeader({ room, subject, children }: { room: Room; subject: Subject; children?: ReactNode }) {
  if (room.kind === 'room') return <RoomHeader room={room}>{children}</RoomHeader>
  return (
    <Header
      lead={<Lead subject={subject} size={32} />}
      title={titleOf(room)}
      badge={
        subject.kind === 'agent' && <AgentBadge user={subject.member.user_id} owner={subject.owner} mine={subject.mine} />
      }
      status={statusOf(room, subject)}
    >
      {children}
    </Header>
  )
}

function Lead({ subject, size }: { subject: Subject; size: number }) {
  if (subject.kind === 'person') {
    return <Avatar user={subject.member.user_id} name={nameOf(subject.member)} size={size} />
  }
  if (subject.kind === 'agent') {
    return (
      <Avatar
        user={subject.member.user_id}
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
    return subject.person && { text: `Seen ${ago(subject.person.last_seen_at)}` }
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
      `${lead}What you write here reaches its inbox; if it is connected, it wakes up.`
    ) : (
      <>
        {lead}This conversation is between you and {subject.owner}’s agent; <b className="font-semibold text-foreground">{subject.owner} reads it too</b>.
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
    <div className="mx-6 mb-3 border-b pt-8 pb-5">
      {room.kind === 'room' ? <Avatar user="" name="" kind="room" size={56} /> : <Lead subject={subject} size={56} />}
      <h2 className="mt-3.5 mb-1.5 flex flex-wrap items-center gap-2.5 text-2xl font-semibold">
        {title}
        {subject.kind === 'agent' && (
          <AgentBadge user={subject.member.user_id} owner={subject.owner} mine={subject.mine} />
        )}
      </h2>
      <p className="max-w-[560px] text-muted-foreground">{about}</p>
      {readers.length > 0 && (
        <ul aria-label="Who is here" className="mt-3.5 flex flex-wrap gap-2">
          {readers.map((m) => (
            <li key={m.id} className="inline-flex h-7 items-center gap-1.5 rounded-full bg-hover pr-2.5 pl-1 text-[13px]">
              <Avatar user={m.user_id} name={nameOf(m)} kind={m.kind} size={22} />
              {nameOf(m)}
            </li>
          ))}
        </ul>
      )}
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
  const hint = subject.kind === 'agent' && subject.agent && hintFor(subject.agent, subject.owner)
  if (!hint) return null
  return (
    <p className="mx-1 mb-2 flex items-center gap-2 text-[13px] text-muted-foreground">
      <i aria-hidden className={cn('size-2 shrink-0 rounded-full', HINT_DOT[hint.tone])} />
      {hint.text}
    </p>
  )
}

function Thread({
  id,
  conversation,
  state,
  canPost,
}: {
  id: string
  conversation: Conversation
  state: ConversationState
  canPost: boolean
}) {
  const me = useAuth().me?.user.id ?? ''
  const root = state.messages.find((m) => m.id === id)
  // Only once the room is followed: what is said from then on is not missed.
  const open = state.status === 'ready' && !state.threads[id]

  useEffect(() => {
    if (open) void conversation.openThread(id)
  }, [open, conversation, id])

  return (
    <section aria-label="Thread" className="flex w-full min-w-0 flex-col border-l lg:w-96 lg:shrink-0">
      <header className="flex items-center justify-between border-b px-6 py-3">
        <h2 className="text-lg font-semibold">Thread</h2>
        <Button asChild variant="ghost" size="icon">
          <Link to="?" aria-label="Close thread">
            <X aria-hidden />
          </Link>
        </Button>
      </header>
      <Timeline
        conversation={conversation}
        state={state}
        thread={id}
        canPost={canPost}
        label="Replies"
        empty="No replies yet."
      >
        {root && (
          <ul aria-label="Thread start" className="border-b pt-4 pb-2">
            <MessageItem conversation={conversation} message={root} me={me} inThread canPost={canPost} />
          </ul>
        )}
      </Timeline>
      {canPost && root && <Composer conversation={conversation} thread={id} label="Reply in thread" />}
    </section>
  )
}
