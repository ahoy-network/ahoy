import { Fragment, useEffect, useRef, type ReactNode } from 'react'

import { useAuth } from '@/auth/context'
import { MessageItem, OutgoingItem } from '@/components/conversation/MessageItem'
import { Button } from '@/components/ui/button'
import type { Message } from '@/lib/api'
import type { Conversation, ConversationState } from '@/lib/conversation'

const NEAR = 40 // pixels from the end that still count as being there
const PAUSE = 5 * 60_000 // after it, a message says again who wrote it

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'full' })
const dayOf = (m: Message) => day.format(new Date(m.created_at))

function follows(m: Message, previous?: Message): boolean {
  return (
    !!previous &&
    previous.author.user_id === m.author.user_id &&
    previous.author.workspace_id === m.author.workspace_id &&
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
  children,
}: {
  conversation: Conversation
  state: ConversationState
  thread?: string
  canPost: boolean
  label: string
  empty: string
  /** Hears whether the last message is in view. */
  onEnd?: (end: boolean) => void
  /** Goes before the messages. */
  children?: ReactNode
}) {
  const me = useAuth().me?.user.id ?? ''
  const box = useRef<HTMLDivElement>(null)
  const stretch = thread ? state.threads[thread] : state
  const outbox = state.outbox.filter((o) => o.thread === thread)
  const sent = outbox.at(-1)?.key

  useEffect(() => {
    if (sent && box.current) box.current.scrollTop = 0
  }, [sent])

  const ready = stretch?.status === 'ready'
  const messages = ready ? state.messages.filter((m) => m.thread_id === thread && m.seq >= stretch.from) : []

  return (
    // Reversed, so that the browser keeps the end in view as messages arrive
    // and the place when older ones load.
    <div
      ref={box}
      className="flex min-h-0 flex-1 flex-col-reverse overflow-y-auto"
      onScroll={(e) => onEnd?.(Math.abs(e.currentTarget.scrollTop) < NEAR)}
    >
      <div className="mb-auto pb-4">
        {children}
        {(!stretch || stretch.status === 'loading') && (
          <p role="status" className="px-6 py-4 text-muted-foreground">
            Loading…
          </p>
        )}
        {stretch?.error && (
          <div className="space-y-3 px-6 py-4">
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
        {ready && stretch.more && (
          <div className="px-6 py-4">
            <Button
              variant="outline"
              size="sm"
              disabled={stretch.loadingOlder}
              onClick={() => void conversation.loadOlder(thread)}
            >
              Load older messages
            </Button>
          </div>
        )}
        {ready && messages.length === 0 && outbox.length === 0 && (
          <p className="px-6 py-4 text-muted-foreground">{empty}</p>
        )}
        <ol aria-label={label}>
          {messages.map((m, i) => {
            const previous = messages[i - 1]
            const newDay = !previous || dayOf(previous) !== dayOf(m)
            return (
              <Fragment key={m.id}>
                {newDay && !thread && (
                  <li className="mt-4 flex items-center gap-3 px-6 text-xs text-muted-foreground">
                    <span className="h-px flex-1 bg-border" />
                    {dayOf(m)}
                    <span className="h-px flex-1 bg-border" />
                  </li>
                )}
                <MessageItem
                  conversation={conversation}
                  message={m}
                  me={me}
                  follows={!newDay && follows(m, previous)}
                  inThread={!!thread}
                  canPost={canPost}
                />
              </Fragment>
            )
          })}
          {outbox.map((item) => (
            <OutgoingItem key={item.key} conversation={conversation} item={item} />
          ))}
        </ol>
      </div>
    </div>
  )
}
