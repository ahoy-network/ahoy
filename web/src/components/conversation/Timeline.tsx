import { useQuery } from '@tanstack/react-query'
import { ArrowDown } from 'lucide-react'
import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { DraftCard } from '@/components/conversation/DraftCard'
import { ExchangeLine } from '@/components/conversation/ExchangeLine'
import { MessageItem, OutgoingItem } from '@/components/conversation/MessageItem'
import { SessionItem, Writing, type Speakers } from '@/components/conversation/SessionItems'
import { Button } from '@/components/ui/button'
import { fetchEveryMember, type Exchange, type Message } from '@/lib/api'
import { useTeamAgents } from '@/lib/agents'
import type { Conversation, ConversationState } from '@/lib/conversation'
import { useDrafts } from '@/lib/drafts'
import { usePlace } from '@/lib/place'
import { nameOf, roomKeys } from '@/lib/rooms'
import { byOf, inSession, rowsOf, type SessionView } from '@/lib/session'
import { useCallsAbout } from '@/lib/waiting'

const NEAR = 40 // pixels from the end that still count as being there
const FAR = 20 // pages back that it looks for a message
const PAUSE = 5 * 60_000 // after it, a message says again who wrote it

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'full' })
const dayOf = (at: string) => day.format(new Date(at))

function follows(m: Message, previous?: Message): boolean {
  return (
    !!previous &&
    previous.author.user_id === m.author.user_id &&
    previous.author.workspace_id === m.author.workspace_id &&
    previous.author.kind === m.author.kind &&
    // Several systems may have been set up by the same person.
    ((m.author.kind !== 'notice' && m.author.kind !== 'outside') || previous.author.name === m.author.name) &&
    previous.author.outside_id === m.author.outside_id &&
    !previous.scheduled === !m.scheduled &&
    previous.prepared_with?.workspace_id === m.prepared_with?.workspace_id &&
    Date.parse(m.created_at) - Date.parse(previous.created_at) < PAUSE
  )
}

/** The messages of a room, or of one of its threads, from the oldest loaded. */
export function Timeline({
  conversation,
  state,
  thread,
  canPost,
  label,
  empty,
  onEnd,
  toAgent,
  apart,
  until,
  at,
  onArrive,
  place,
  exchanges,
  opened,
  asks,
  children,
  start,
  session,
  who,
  waiting,
}: {
  conversation: Conversation
  state: ConversationState
  thread?: string
  canPost: boolean
  label: string
  /** What to say when there is nothing. */
  empty?: string
  /** Hears whether the last message is in view. */
  onEnd?: (end: boolean) => void
  /** Everything the caller says here reaches an agent, so their last message says what became of it. */
  toAgent?: boolean
  /** Agents speak as themselves; see MessageItem. */
  apart?: boolean
  /** A message to go to, once. */
  at?: string
  /** Hears its position once it is in sight, or nothing when it is not there. */
  onArrive?: (seq?: number) => void
  /** Leaves out what was said after it. */
  until?: string
  /** The page of the conversation, when it is shown in another. */
  place?: string
  /** What agents said to each other, to show folded among the messages. */
  exchanges?: Exchange[]
  /** The exchange that is open. */
  opened?: string
  /**
   * Offers the caller's agents to prepare answers. Everything others say is for
   * the caller in the direct message of two people; in a room, what calls them.
   */
  asks?: 'direct' | 'room'
  /** Goes before the messages. */
  children?: ReactNode
  /** Goes before the messages once the first one is loaded. */
  start?: ReactNode
  /** What happened in the agent's own program, to show with what was said here. */
  session?: SessionView
  who?: Speakers
  /** Why nothing is shown yet: what is there would move when the rest comes. */
  waiting?: string
}) {
  const me = useAuth().me?.user.id ?? ''
  // Its drafts are there.
  const openThread = useSearchParams()[0].get('thread')
  const [away, setAway] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const hold = usePlace(box)
  const stretch = thread ? state.threads[thread] : state
  const outbox = state.outbox.filter((o) => o.thread === thread)
  const sent = outbox.at(-1)?.key

  useEffect(() => {
    if (sent && box.current) box.current.scrollTop = 0
  }, [sent])

  const ready = stretch?.status === 'ready' && !waiting
  const there = ready ? state.messages.find((m) => m.id === at && m.seq >= stretch.from)?.seq : undefined
  const nowhere = ready && !there && !stretch.loadingOlder
  const farther = nowhere && stretch.more && !stretch.error ? stretch.from : undefined
  const went = useRef<{ at?: string; loads: number; from?: number }>({ loads: 0 })

  useEffect(() => {
    if (!at || went.current.at === at) return
    if (farther !== undefined && went.current.loads < FAR) {
      if (went.current.from === farther) return // on its way
      went.current = { loads: went.current.loads + 1, from: farther }
      void conversation.loadOlder(thread)
    } else if (there || nowhere) {
      went.current = { at, loads: 0 }
      box.current?.querySelector('[data-at]')?.scrollIntoView?.({ block: 'center' })
      // The browser tells that it moved only later.
      onEnd?.(Math.abs(box.current?.scrollTop ?? 0) < NEAR)
      onArrive?.(there)
    }
  }, [at, there, nowhere, farther, conversation, thread, onEnd, onArrive])

  const messages = ready
    ? state.messages.filter(
        (m) =>
          m.thread_id === thread && m.seq >= stretch.from && (!until || Date.parse(m.created_at) <= Date.parse(until)),
      )
    : []
  const members = useQuery({
    queryKey: roomKeys.everyMember(conversation.room),
    queryFn: () => fetchEveryMember(conversation.room),
  })
  const ownerOf = (m: Message) => {
    const owner = members.data?.find((p) => p.kind === 'person' && p.user_id === m.author.user_id)
    return owner && nameOf(owner)
  }
  // Messages from before what is loaded of the session wait while there is more to load.
  const rows = rowsOf(
    messages,
    session && { entries: waiting ? [] : session.entries, more: !!session.loadEarlier },
    ready ? exchanges : [],
  )
  const drafts = useDrafts().data?.filter((d) => d.room.id === conversation.room)
  const callsAbout = useCallsAbout()
  // What answers nothing has no message to be under.
  const loose = ready ? (drafts?.filter((d) => !d.message && d.thread_id === thread) ?? []) : []
  const helped = useTeamAgents(!!asks).data?.some((a) => a.mine) && canPost && !!asks
  const forMe = (m: Message) => asks === 'direct' || m.mentions.some((x) => x.user_id === me && !x.workspace_id)
  const unanswered = helped ? [...messages].reverse().find((m) => !m.deleted_at && (m.author.user_id === me || forMe(m))) : undefined
  const askFor = (m: Message) => {
    if (!helped || m.author.user_id === me || drafts?.some((d) => d.message?.id === m.id && d.origin === 'asked')) return undefined
    return m === unanswered && m.replies === 0 ? 'show' : 'offer'
  }
  const writing = session?.doing.text
  const last = rows.at(-1)
  const lastMine = [...messages]
    .reverse()
    .find((m) => m.author.kind === 'person' && m.author.user_id === me && !m.deleted_at)
  const tracked = lastMine && (toAgent || lastMine.mentions.some((x) => x.workspace_id)) ? lastMine.id : undefined

  return (
    // Reversed, so that the browser keeps the end in view as messages arrive
    // and the place when older ones load.
    <div
      ref={box}
      data-messages
      className="flex min-h-0 flex-1 flex-col-reverse overflow-y-auto"
      onScroll={(e) => {
        const end = Math.abs(e.currentTarget.scrollTop) < NEAR
        setAway(!end)
        hold(end)
        onEnd?.(end)
      }}
    >
      {session && away && (
        <div className="sticky bottom-3 z-10 flex h-0 items-end justify-center">
          <Button variant="outline" size="sm" className="bg-card shadow-overlay" onClick={() => box.current?.scrollTo({ top: 0 })}>
            <ArrowDown aria-hidden /> Go to the latest
          </Button>
        </div>
      )}
      <div className="mx-auto mb-auto w-full max-w-[840px] pb-3">
        {children}
        {(waiting || !stretch || stretch.status === 'loading') && (
          <p role="status" className="px-5 py-4 text-muted-foreground">
            {waiting ?? 'Loading…'}
          </p>
        )}
        {stretch?.error && (
          <div className="space-y-3 px-5 py-4">
            <p role="alert">{stretch.error.message}</p>
            {!ready && (
              <Button
                variant="outline"
                onClick={() => void (thread ? conversation.openThread(thread) : conversation.load())}
              >
                Try again
              </Button>
            )}
          </div>
        )}
        {ready && (session?.loadEarlier || stretch.more) && (
          <div className="px-5 py-4">
            <Button
              variant="outline"
              size="sm"
              disabled={stretch.loadingOlder || session?.loadingEarlier}
              onClick={() => {
                session?.loadEarlier?.()
                if (stretch.more) void conversation.loadOlder(thread)
              }}
            >
              {session?.loadingEarlier ? 'Loading…' : session ? 'Load earlier' : 'Load older messages'}
            </Button>
          </div>
        )}
        {ready && (session || !stretch.more) && start}
        {ready && empty && rows.length === 0 && outbox.length === 0 && loose.length === 0 && !writing && (
          <p className="px-5 py-4 text-muted-foreground">{empty}</p>
        )}
        <ol aria-label={label}>
          {rows.map((row, i) => {
            const previous = rows[i - 1]
            const newDay = !previous || dayOf(previous.at) !== dayOf(row.at)
            const m = row.kind === 'message' ? row.message : undefined
            return (
              <Fragment key={row.id}>
                {newDay && !thread && (
                  <li className="mt-[18px] mb-0.5 flex items-center gap-3 px-5 text-xs font-medium text-faint">
                    {dayOf(row.at)}
                    <span className="h-px flex-1 bg-border" />
                  </li>
                )}
                {m && (
                  <MessageItem
                    conversation={conversation}
                    message={m}
                    me={me}
                    follows={
                      !newDay &&
                      (row.kind === 'message' && row.within
                        ? byOf(previous) === 'agent'
                        : previous.kind === 'message' && follows(m, previous.message))
                    }
                    inThread={!!thread}
                    place={place}
                    canPost={canPost}
                    owner={m.author.kind === 'agent' ? ownerOf(m) : undefined}
                    apart={apart}
                    receipts={m.id === tracked && !inSession(m.id, messages, session?.entries)}
                    at={m.id === at}
                    ask={askFor(m)}
                    drafts={drafts?.filter((d) => d.message?.id === m.id && (!!thread || !d.thread_id || d.thread_id !== openThread))}
                    calls={thread || m.id !== openThread ? callsAbout(m.id) : undefined}
                    viaAhoy={!!session && !(row.kind === 'message' && row.within)}
                    whole={i === rows.length - 1}
                  />
                )}
                {row.kind === 'exchange' && <ExchangeLine exchange={row.exchange} open={opened === row.id} />}
                {(row.kind === 'entry' || row.kind === 'tools') && who && (
                  <SessionItem row={row} follows={!newDay && byOf(previous) === byOf(row)} who={who} />
                )}
              </Fragment>
            )
          })}
          {writing && who && <Writing text={writing} follows={!!last && byOf(last) === 'agent'} who={who} />}
          {loose.map((d) => (
            <li key={d.id} className="mt-2 pr-5 pl-[calc(30px+32px*var(--face,1))]">
              <DraftCard draft={d} />
            </li>
          ))}
          {outbox.map((item) => (
            <OutgoingItem key={item.key} conversation={conversation} item={item} />
          ))}
        </ol>
      </div>
    </div>
  )
}
