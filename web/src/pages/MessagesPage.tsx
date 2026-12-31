import { Search, SquarePen, X } from 'lucide-react'
import { useState } from 'react'
import { NavLink, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { NewMessage } from '@/components/NewMessage'
import { Page } from '@/components/Page'
import { TalkFace, TalkName } from '@/components/Talk'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/segmented'
import { PRESENCE } from '@/lib/agents'
import type { Room } from '@/lib/api'
import { isReady, useDrafts } from '@/lib/drafts'
import { plain } from '@/lib/markdown'
import { Permission } from '@/lib/permissions'
import { nameOf, othersIn, ownAgentIn, ownerOf, pathOf } from '@/lib/rooms'
import { matches } from '@/lib/search'
import { usePresenceIn, useTalks, whenOf, type Talk } from '@/lib/talks'
import { cn } from '@/lib/utils'

const SHOWS = ['all', 'unread', 'people', 'agents'] as const
type Show = (typeof SHOWS)[number]

const isIn = (show: Show, { dm, unread }: Talk) =>
  show === 'all' || (show === 'unread' ? unread > 0 : othersIn(dm).some((m) => m.kind === (show === 'people' ? 'person' : 'agent')))

/** Everyone in it and whose agents they are, to find it by any of them. */
const calledIn = (dm: Room) =>
  othersIn(dm)
    .flatMap((m) => [nameOf(m), m.handle, m.kind === 'agent' && nameOf(ownerOf(dm, m))])
    .join(' ')

const NONE: Record<Exclude<Show, 'all'>, string> = {
  unread: 'You have read everything.',
  people: 'No messages with people yet.',
  agents: 'No messages with agents yet.',
}

/** The direct messages, with the last thing said in each. */
export function MessagesPage({ beside }: { /** Another page is open, and the address is of that one. */ beside?: boolean }) {
  const { can } = useAuth()
  const { talks, loading, error } = useTalks()
  const waits = new Set(useDrafts().data?.filter(isReady).map((d) => d.room.id))
  const [writing, setWriting] = useState(false)
  const [params, setParams] = useSearchParams()
  const [here, setHere] = useState<Show>('all')
  const show = beside ? here : (SHOWS.find((s) => s === params.get('show')) ?? 'all')
  const [query, setQuery] = useState('')
  // What one looks for is found whatever is shown.
  const shown = talks.filter((t) => (query.trim() ? matches(calledIn(t.dm), query) : isIn(show, t)))
  const unread = talks.filter((t) => t.unread > 0).length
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
      tabs={
        talks.length > 0 && (
          <div className="-mx-5 space-y-2.5 px-3 pb-2.5 short:flex short:items-center short:gap-3 short:space-y-0">
            <label className="flex h-[30px] items-center gap-2 rounded-md border bg-background px-2 text-[13px] text-faint finger:h-11 finger:gap-2.5 finger:rounded-full finger:border-transparent finger:bg-field finger:px-4 finger:text-base short:h-9 short:flex-1">
              <Search className="size-3.5 shrink-0 finger:size-[18px]" aria-hidden />
              <input
                aria-label="Search by name"
                placeholder="Search by name"
                autoComplete="off"
                spellCheck={false}
                enterKeyHint="search"
                className="min-w-0 flex-1 bg-transparent text-foreground outline-none placeholder:text-faint"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') setQuery('')
                  if (e.key === 'Enter') e.currentTarget.blur()
                }}
              />
              {query && (
                <button type="button" aria-label="Clear" className="-mr-2 grid size-7 shrink-0 place-items-center rounded-full hover:text-foreground finger:size-9" onClick={() => setQuery('')}>
                  <X className="size-4" aria-hidden />
                </button>
              )}
            </label>
            {!query.trim() && (
              <div className="-mx-3 overflow-x-auto px-3 [scrollbar-width:none] short:mx-0 short:px-0">
                <Segmented<Show>
                  label="Show"
                  className="w-max flex-nowrap finger:gap-1.5"
                  value={show}
                  onChange={(next) => (beside ? setHere(next) : setParams(next === 'all' ? {} : { show: next }, { replace: true }))}
                  options={[
                    { value: 'all', label: 'All' },
                    { value: 'unread', label: unread > 0 ? `Unread ${unread}` : 'Unread' },
                    { value: 'people', label: 'People' },
                    { value: 'agents', label: 'Agents' },
                  ]}
                />
              </div>
            )}
          </div>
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
          <p className="text-muted-foreground">What you write with people and agents shows here.</p>
        </div>
      )}
      {!loading && talks.length > 0 && shown.length === 0 && (
        <p className="px-5 py-5 text-muted-foreground">{query.trim() ? `Nobody here is called “${query.trim()}”.` : show !== 'all' && NONE[show]}</p>
      )}
      {!loading && shown.length > 0 && (
        <ul aria-label="Direct messages" className="mx-auto w-full max-w-[760px] px-2 py-1">
          {shown.map((t) => (
            <Line key={t.dm.id} talk={t} draft={waits.has(t.dm.id)} />
          ))}
        </ul>
      )}
      {writing && <NewMessage onClose={() => setWriting(false)} />}
    </Page>
  )
}

function Line({ talk: { dm, last, unread }, draft }: { talk: Talk; draft: boolean }) {
  const me = useAuth().me?.user.id ?? ''
  // The chat with an agent of theirs is one of its views.
  const own = ownAgentIn(dm, me)
  const presence = usePresenceIn(dm)
  const files = last?.last.files ?? 0
  const text = last && (plain(last.last.text) || (files === 1 ? 'Sent a file' : files ? `Sent ${files} files` : ''))
  const who = last?.author.kind === 'person' && last.author.user_id === me ? 'You' : last && othersIn(dm).length > 1 ? nameOf(last.author) : ''
  return (
    <li>
      <NavLink
        to={own ? `/agents/${own.workspace_id}` : pathOf(dm)}
        className={({ isActive }) =>
          cn('flex items-center gap-3 rounded-[10px] px-3 py-2.5 select-none [-webkit-touch-callout:none] hover:bg-hover active:bg-selected', isActive && 'bg-selected')
        }
      >
        <TalkFace dm={dm} size={40} offline />
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-2">
            <span className={cn('min-w-0 flex-1 truncate font-medium', unread > 0 && 'font-semibold')}>
              <TalkName dm={dm} />
            </span>{' '}
            {presence && <span className="sr-only">{PRESENCE[presence]}</span>}{' '}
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
