import { Link } from 'react-router-dom'

import { Avatar } from '@/components/Avatar'
import { ago } from '@/lib/agents'
import type { Message } from '@/lib/api'
import { useCalled } from '@/lib/called'
import { plain } from '@/lib/markdown'
import { nameOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'

/** What there is in the thread of a message, under it: who replied, the last thing said and what is new. */
export function ThreadLine({ message, to, apart, className }: { message: Message; to: string; apart?: boolean; className?: string }) {
  const called = useCalled(message.room_id, apart)
  const { thread, replies } = message
  const count = `${replies} ${replies === 1 ? 'reply' : 'replies'}`
  if (!thread) {
    return (
      <Link to={to} className="text-[13px] font-medium text-link underline-offset-4 hover:underline">
        {count}
      </Link>
    )
  }
  const { last, authors, unread } = thread
  // Two agents of someone have the face of that person.
  const faces = new Map(authors.map((a) => [called(a).asPerson || a.kind === 'person' ? a.user_id : a.workspace_id, a]))
  const by = authors[0] && called(authors[0])
  const text = plain(last.text) || (last.files ? (last.files === 1 ? 'Sent a file' : `Sent ${last.files} files`) : '')
  return (
    <Link
      to={to}
      className={cn(
        'mt-1 -ml-1.5 flex w-fit max-w-full items-center gap-2.5 rounded-md border border-transparent px-1.5 py-1 text-[13px] hover:border-border hover:bg-background active:bg-selected finger:min-h-11',
        className,
      )}
    >
      <span aria-hidden className="flex shrink-0 -space-x-1.5 [--ring:var(--bg-main)]">
        {[...faces].map(([id, a]) => {
          const { name, asPerson } = called(a)
          return <Avatar key={id} user={a.user_id} agent={a.workspace_id} name={name} kind={asPerson ? 'person' : a.kind} size={22} />
        })}
      </span>
      <span className="min-w-0">
        <span className="flex items-baseline gap-2">
          <span className="shrink-0 font-medium text-link">{count}</span>
          {unread > 0 && (
            <span className="flex shrink-0 items-center gap-1 font-medium text-foreground">
              <i aria-hidden className="size-[7px] rounded-full bg-unread" />
              {unread} new
            </span>
          )}
          <time dateTime={last.created_at} className="min-w-0 truncate text-xs text-faint">
            {ago(last.created_at)}
          </time>
        </span>
        <span className={cn('block truncate', unread > 0 ? 'text-foreground' : 'text-muted-foreground')}>
          {by && `${by.says}${by.asPerson && by.says === 'You' ? ` with ${nameOf(authors[0]!)}` : ''}: `}
          {text}
        </span>
      </span>
    </Link>
  )
}
