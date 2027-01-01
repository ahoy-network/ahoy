import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useEffect, useSyncExternalStore } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { Composer } from '@/components/conversation/Composer'
import { MessageItem } from '@/components/conversation/MessageItem'
import { Timeline } from '@/components/conversation/Timeline'
import { BackLink } from '@/components/BackLink'
import { Button } from '@/components/ui/button'
import { fetchEveryMember, fetchRoom, type Exchange } from '@/lib/api'
import { useEveryone, useTeamAgents } from '@/lib/agents'
import { useDrafts } from '@/lib/drafts'
import { called, capital } from '@/lib/exchanges'
import { Permission } from '@/lib/permissions'
import { nameOf, roomKeys } from '@/lib/rooms'
import { useCallsAbout } from '@/lib/waiting'
import { useLive } from '@/live/context'

/** An exchange beside the conversation it is shown in. Its place in the address is `id`. */
export function ExchangePanel({ id, exchange }: { id: string; exchange?: Exchange }) {
  const [roomId = '', root] = id.split('.')
  const { me, can } = useAuth()
  const user = me?.user.id ?? ''
  const conversation = useLive().conversation(roomId)
  const state = useSyncExternalStore(conversation.subscribe, conversation.snapshot)
  const room = useQuery({
    queryKey: roomKeys.detail(roomId),
    queryFn: () => fetchRoom(roomId),
  })
  const members = useQuery({
    queryKey: roomKeys.everyMember(roomId),
    queryFn: () => fetchEveryMember(roomId),
  })
  const people = useEveryone().data
  const role = room.data?.role

  useEffect(() => {
    if (role === undefined) return
    conversation.start(role)
    return () => conversation.stop()
  }, [conversation, role])

  // Only once the room is followed: what is said from then on is not missed.
  const ready = state.status === 'ready'
  const thread = root ? state.threads[root] : undefined
  useEffect(() => {
    if (ready && root && !thread) void conversation.openThread(root)
  }, [ready, root, thread, conversation])

  const shown = ready && (!root || thread?.status === 'ready')
  useEffect(() => {
    if (shown) conversation.markRead()
  }, [shown, state.seq, conversation])

  // What came before the threads may be further back than what is loaded.
  const until = root ? undefined : exchange?.at
  const behind =
    ready &&
    !!until &&
    state.more &&
    !state.loadingOlder &&
    !state.error &&
    !state.messages.some((m) => !m.thread_id && m.seq >= state.from && Date.parse(m.created_at) <= Date.parse(until))
  useEffect(() => {
    if (behind) void conversation.loadOlder()
  }, [behind, conversation])

  const first = root ? state.messages.find((m) => m.id === root) : undefined
  const owner = members.data?.find((m) => m.kind === 'person' && m.user_id === first?.author.user_id)
  const drafts = useDrafts().data?.filter((d) => d.message?.id === root)
  const callsAbout = useCallsAbout()
  const answer = [...state.messages].reverse().find((m) => m.thread_id === root && !!root && m.author.workspace_id === exchange?.to[0]?.workspace_id)
  const canPost = can(Permission.MessageSend) && !!room.data?.actions.includes('post')
  const reader = members.data?.find((m) => m.kind === 'person' && m.user_id !== user)

  return (
    <section aria-label="Between agents" className="flex w-full min-w-0 flex-col border-l one:border-l-0 lg:w-96 lg:shrink-0">
      <header className="flex h-12 shrink-0 items-center justify-between border-b pr-2 pl-5 finger:h-14 in-data-tight:hidden!">
        <h2 className="font-semibold">Between agents</h2>
        <Button asChild variant="ghost" size="icon">
          <BackLink to="?" aria-label="Close">
            <X aria-hidden />
          </BackLink>
        </Button>
      </header>
      {exchange && (
        <div className="space-y-2 border-b px-5 py-3">
          <ul aria-label="Who takes part" className="space-y-1.5">
            {[exchange.from, ...exchange.to].map((p, i) => (
              <li key={p.workspace_id ?? p.user_id} className="flex items-center gap-2">
                <Avatar
                  user={p.user_id}
                  agent={p.workspace_id}
                  name={nameOf(p)}
                  kind={p.workspace_id ? 'agent' : 'person'}
                  size={20}
                />
                <span className="min-w-0 truncate text-[13px]">
                  {capital(called(p, user, people))} <span className="text-faint">{i === 0 ? 'asked' : ''}</span>
                </span>
              </li>
            ))}
          </ul>
          <Note exchange={exchange} reviewed={answer?.reviewed} />
        </div>
      )}
      {room.isError ? (
        <p role="alert" className="flex-1 px-5 py-4">
          {room.error.message}
        </p>
      ) : (
        <Timeline
          conversation={conversation}
          state={state}
          thread={root}
          until={until}
          place={`/dms/${roomId}`}
          canPost={canPost && !!root}
          apart
          label={root ? 'Replies' : 'Messages'}
          empty={root ? 'No answer yet.' : undefined}
        >
          {first && (
            <ul aria-label="Question" className="pt-3 pb-1">
              <MessageItem
                conversation={conversation}
                message={first}
                me={user}
                owner={owner && nameOf(owner)}
                inThread
                whole
                canPost={canPost}
                apart
                drafts={drafts}
                calls={callsAbout(first.id)}
              />
            </ul>
          )}
        </Timeline>
      )}
      {root && canPost && first && (
        <Composer key={root} conversation={conversation} thread={root} label="Write in this thread" />
      )}
      <p className="px-5 pb-3 text-xs text-faint">
        {!root && 'This is from before each question had its own thread. '}
        {reader ? `${nameOf(reader)} reads this too.` : 'Only you read this.'}{' '}
        {!root && (
          <Link to={`/dms/${roomId}`} className="text-link underline-offset-4 hover:underline">
            Open the whole conversation
          </Link>
        )}
      </p>
    </section>
  )
}

/** Whether the answer was looked at by a person, or why there is none. */
function Note({ exchange: x, reviewed }: { exchange: Exchange; reviewed?: boolean }) {
  const agents = useTeamAgents().data
  const people = useEveryone().data
  const [to] = x.to
  if (!to || !x.message_id) return null
  const agent = agents?.find((a) => a.id === to.workspace_id)
  const mine = agent?.mine
  let text: string
  if (x.answered) {
    if (!x.from.workspace_id) return null
    const owner = people?.find((p) => p.id === to.user_id)
    if (reviewed) text = mine ? `You reviewed what ${nameOf(to)} answered.` : `${owner?.name || 'Its owner'} reviewed what ${nameOf(to)} answered.`
    else text = mine
      ? `${nameOf(to)} answered on its own. You can correct it here.`
      : `${nameOf(to)} answered on its own, without ${owner?.name || 'its owner'} reviewing it.`
  } else if (agent && !agent.session?.online)
    text = `${nameOf(to)} is offline. It will read the question when it is back.`
  else return null
  return <p className="text-[13px] text-muted-foreground">{text}</p>
}
