import { SquarePen } from 'lucide-react'
import { useState } from 'react'
import { NavLink } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { NewMessage } from '@/components/NewMessage'
import { Page } from '@/components/Page'
import { TalkFace, TalkName } from '@/components/Talk'
import { Button } from '@/components/ui/button'
import { isReady, useDrafts } from '@/lib/drafts'
import { plain } from '@/lib/markdown'
import { Permission } from '@/lib/permissions'
import { nameOf, othersIn, pathOf } from '@/lib/rooms'
import { usePresenceIn, useTalks, whenOf, type Talk } from '@/lib/talks'
import { cn } from '@/lib/utils'

/** The direct messages, with the last thing said in each. */
export function MessagesPage() {
  const { can } = useAuth()
  const { talks, loading, error } = useTalks()
  const waits = new Set(useDrafts().data?.filter(isReady).map((d) => d.room.id))
  const [writing, setWriting] = useState(false)
  return (
    <Page
      title="Messages"
      wide
      actions={
        can(Permission.MessageSend) && (
          <Button variant="ghost" size="icon" className="-mr-2" aria-label="New direct message" onClick={() => setWriting(true)}>
            <SquarePen aria-hidden />
          </Button>
        )
      }
    >
      <div className="px-5">
        <FormError error={error} />
      </div>
      {loading && !error && (
        <p role="status" className="px-5 py-4 text-muted-foreground">
          Loading…
        </p>
      )}
      {!loading && talks.length === 0 && (
        <div className="px-5 py-5">
          <p className="font-semibold">No messages yet</p>
          <p className="text-muted-foreground">What you and someone else write to each other shows here.</p>
        </div>
      )}
      {!loading && (
        <ul aria-label="Direct messages" className="mx-auto w-full max-w-[760px] px-2 py-1">
          {talks.map((t) => (
            <Line key={t.dm.id} talk={t} draft={waits.has(t.dm.id)} />
          ))}
        </ul>
      )}
      {writing && <NewMessage onClose={() => setWriting(false)} />}
    </Page>
  )
}

function Line({ talk: { dm, last, unread }, draft }: { talk: Talk; draft: boolean }) {
  const me = useAuth().me?.user.id
  const online = usePresenceIn(dm) === 'online'
  const files = last?.last.files ?? 0
  const text = last && (plain(last.last.text) || (files === 1 ? 'Sent a file' : files ? `Sent ${files} files` : ''))
  const who = last?.author.kind === 'person' && last.author.user_id === me ? 'You' : last && othersIn(dm).length > 1 ? nameOf(last.author) : ''
  return (
    <li>
      <NavLink
        to={pathOf(dm)}
        className={({ isActive }) =>
          cn('flex items-center gap-3 rounded-[10px] px-3 py-2.5 select-none [-webkit-touch-callout:none] hover:bg-hover active:bg-selected', isActive && 'bg-selected')
        }
      >
        <TalkFace dm={dm} size={40} />
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-2">
            <span className={cn('min-w-0 flex-1 truncate font-medium', unread > 0 && 'font-semibold')}>
              <TalkName dm={dm} />
            </span>{' '}
            {online && <span className="sr-only">online</span>}{' '}
            {last && (
              <time dateTime={last.last.created_at} className={cn('shrink-0 text-xs text-faint', unread > 0 && 'font-medium text-link')}>
                {whenOf(last.last.created_at)}
              </time>
            )}
          </span>{' '}
          <span className="flex items-center gap-2">
            <span className={cn('min-w-0 flex-1 truncate text-sm text-muted-foreground', unread > 0 && 'text-foreground')}>
              {who && `${who}: `}
              {text}
            </span>{' '}
            {unread > 0 ? (
              <span className="grid h-5 min-w-5 shrink-0 place-items-center rounded-full bg-primary px-1.5 text-[11px] font-semibold text-primary-foreground tabular-nums">
                {unread > 99 ? '99+' : unread}
                <span className="sr-only"> unread</span>
              </span>
            ) : (
              draft && <span className="shrink-0 text-xs font-medium text-attention">draft</span>
            )}
          </span>
        </span>
      </NavLink>
    </li>
  )
}
