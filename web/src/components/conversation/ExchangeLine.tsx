import { ArrowRight, Bot } from 'lucide-react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import type { Exchange } from '@/lib/api'
import { useEveryone } from '@/lib/agents'
import { isReady, useDrafts } from '@/lib/drafts'
import { called, capital, idOf } from '@/lib/exchanges'
import { cn } from '@/lib/utils'

const clock = new Intl.DateTimeFormat(undefined, { timeStyle: 'short' })

/** What two agents said to each other, folded in a line that opens beside the conversation. */
export function ExchangeLine({ exchange: x, open }: { exchange: Exchange; open: boolean }) {
  const me = useAuth().me?.user.id ?? ''
  const people = useEveryone().data
  const waits = useDrafts().data?.some((d) => isReady(d) && !!x.message_id && d.room.id === x.room_id && d.thread_id === x.message_id)
  const to = x.to.map((p) => called(p, me, people)).join(', ') || 'a deleted agent'
  return (
    <li className="mx-3 mt-2.5 px-2">
      <Link
        to={open ? '?' : `?exchange=${idOf(x)}`}
        aria-expanded={open}
        className={cn(
          'flex min-h-9 items-center gap-2.5 rounded-md border px-2.5 py-1.5 text-[13px] text-muted-foreground hover:bg-hover finger:min-h-11',
          open && 'bg-selected',
        )}
      >
        <Bot className="size-4 shrink-0" aria-hidden />
        <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1.5">
          <span className="font-medium break-words text-foreground">{capital(called(x.from, me, people))}</span>{' '}
          <ArrowRight className="size-3.5 shrink-0" aria-hidden />
          <span className="sr-only">to</span> <span className="font-medium break-words text-foreground">{to}</span>{' '}
          <span>
            · {x.messages} {x.messages === 1 ? 'message' : 'messages'}
            {!x.answered && ' · no answer yet'}
          </span>
        </span>{' '}
        {waits && <span className="shrink-0 font-medium text-attention">Answer to send</span>}{' '}
        {x.unread && (
          <span className="shrink-0 font-semibold text-link">
            New <span className="sr-only">from a person</span>
          </span>
        )}{' '}
        <time dateTime={x.last_at} className="shrink-0 text-xs text-faint tabular-nums">
          {clock.format(new Date(x.last_at))}
        </time>
      </Link>
    </li>
  )
}
