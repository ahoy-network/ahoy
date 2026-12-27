import { Bot, FileText, Settings2, X } from 'lucide-react'
import { useEffect, useState, useSyncExternalStore } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Composer } from '@/components/conversation/Composer'
import { MessageItem } from '@/components/conversation/MessageItem'
import { Timeline } from '@/components/conversation/Timeline'
import { Button } from '@/components/ui/button'
import type { Room } from '@/lib/api'
import type { Conversation, ConversationState } from '@/lib/conversation'
import { Permission } from '@/lib/permissions'
import { nameOf, otherSide, pathOf, titleOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'
import { useLive } from '@/live/context'

const onVisibility = (listener: () => void) => {
  document.addEventListener('visibilitychange', listener)
  return () => document.removeEventListener('visibilitychange', listener)
}
const isVisible = () => document.visibilityState === 'visible'

/** What is said in a room or a direct message the caller is in. */
export function ConversationView({ room }: { room: Room }) {
  const { can } = useAuth()
  const [params] = useSearchParams()
  const conversation = useLive().conversation(room.id)
  const state = useSyncExternalStore(conversation.subscribe, conversation.snapshot)
  const visible = useSyncExternalStore(onVisibility, isVisible)
  const [atEnd, setAtEnd] = useState(true)
  const thread = params.get('thread')
  const canPost = can(Permission.MessageSend) && room.actions.includes('post')
  const title = room.kind === 'dm' ? titleOf(room) : `#${room.slug}`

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
        <Header room={room} />
        <Timeline
          conversation={conversation}
          state={state}
          canPost={canPost}
          label="Messages"
          empty="Nobody has said anything yet."
          onEnd={setAtEnd}
        />
        {canPost ? (
          <Composer conversation={conversation} label={`Message ${title}`} />
        ) : (
          <p className="border-t p-4 text-sm text-muted-foreground">You can read this conversation, but not write in it.</p>
        )}
      </section>
      {thread && <Thread key={thread} id={thread} conversation={conversation} state={state} canPost={canPost} />}
    </div>
  )
}

function Header({ room }: { room: Room }) {
  const { me } = useAuth()
  const other = room.kind === 'dm' ? otherSide(room) : undefined
  const owner = other?.kind === 'agent' && other.user_id !== me?.user.id && room.with?.find((m) => m.kind === 'person')
  return (
    <header className="flex items-center justify-between gap-4 border-b px-6 py-3">
      <div className="min-w-0">
        <div className="flex items-center gap-2">
          {other?.kind === 'agent' && (
            <Bot className="size-5 shrink-0 text-muted-foreground" aria-label="Agent" role="img" />
          )}
          <h1 className="truncate text-lg font-semibold">{titleOf(room)}</h1>
          <span className="truncate text-muted-foreground">
            {room.kind === 'room' ? `#${room.slug}` : other?.handle && `@${other.handle}`}
          </span>
        </div>
        {room.topic && <p className="truncate text-sm text-muted-foreground">{room.topic}</p>}
        {owner && <p className="text-sm text-muted-foreground">{nameOf(owner)}, its owner, can read this too.</p>}
      </div>
      {room.kind === 'room' && (
        <div className="flex shrink-0 gap-2">
          <Button asChild variant="outline" size="sm">
            <Link to={`${pathOf(room)}/context`}>
              <FileText aria-hidden />
              Context
            </Link>
          </Button>
          <Button asChild variant="outline" size="sm">
            <Link to={`${pathOf(room)}/details`}>
              <Settings2 aria-hidden />
              Details
            </Link>
          </Button>
        </div>
      )}
    </header>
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
