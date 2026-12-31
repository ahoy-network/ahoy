import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { AtSign, CheckCheck, MessageSquareReply } from 'lucide-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { NeedsYou } from '@/components/activity/NeedsYou'
import { Avatar } from '@/components/Avatar'
import { Brief } from '@/components/Brief'
import { FormError } from '@/components/Field'
import { Page } from '@/components/Page'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/segmented'
import { fetchActivity, fetchDMs, fetchJoinedRooms, readActivity, type Activity, type IssuedServerInvitation, type Message, type Room } from '@/lib/api'
import { useUnseen } from '@/lib/activity'
import { useCalled } from '@/lib/called'
import { plain } from '@/lib/markdown'
import { piecesOf } from '@/lib/mentions'
import { activityKey, nameOf, pathOf, roomKeys, titleOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'
import { useWaitingCount } from '@/lib/waiting'
import { useLive } from '@/live/context'

const SHOWS = ['all', 'needs', 'mentions', 'threads'] as const
type Show = (typeof SHOWS)[number]

const EMPTY: Record<Exclude<Show, 'needs'>, [string, string]> = {
  all: ['Nothing yet', 'When someone mentions you or answers in one of your threads, it shows here.'],
  mentions: ['No mentions yet', 'When someone writes your name in a channel, it shows here.'],
  threads: ['No threads yet', 'Threads where you or your agents take part show here.'],
}

/** What waits for the caller's decision and, under it, what others said to them. */
export function ActivityPage({ beside }: { /** Another page is open, and the address is of that one. */ beside?: boolean }) {
  const [params, setParams] = useSearchParams()
  const [here, setHere] = useState<Show>('all')
  const show = beside ? here : (SHOWS.find((s) => s === params.get('show')) ?? 'all')
  const waiting = useWaitingCount()
  const unseen = useUnseen()
  const { sawActivity } = useLive()
  const read = useMutation({ mutationFn: readActivity, onSuccess: sawActivity })
  // What was decided here is told while the page is open, whatever it shows.
  const [notes, setNotes] = useState<string[]>([])
  const [invited, setInvited] = useState<IssuedServerInvitation[]>([])

  return (
    <Page
      title="Activity"
      wide
      actions={
        unseen > 0 && (
          <Button variant="ghost" size="sm" className="-mr-2.5 text-muted-foreground" disabled={read.isPending} onClick={() => read.mutate()}>
            <CheckCheck aria-hidden /> Mark all as read
          </Button>
        )
      }
      tabs={
        <div className="-mx-5 overflow-x-auto px-2.5 pb-2 [scrollbar-width:none]">
          <Segmented<Show>
            label="Show"
            className="w-max flex-nowrap"
            value={show}
            onChange={(next) => beside ? setHere(next) : setParams(next === 'all' ? {} : { show: next }, { replace: true })}
            options={[
              { value: 'all', label: 'All' },
              {
                value: 'needs',
                label: (
                  <span className="flex items-center gap-1.5">
                    Needs you{' '}
                    {waiting > 0 && (
                      <span className="grid h-[18px] min-w-[18px] place-items-center rounded-full bg-primary px-1 text-[11px] font-semibold text-primary-foreground tabular-nums">
                        {waiting}
                      </span>
                    )}
                  </span>
                ),
              },
              { value: 'mentions', label: 'Mentions' },
              { value: 'threads', label: 'Threads' },
            ]}
          />
        </div>
      }
    >
      <div className="mx-auto w-full max-w-[760px] pb-12">
        <div className="px-5">
          <FormError error={read.error} />
        </div>
        {(show === 'all' || show === 'needs') && (
          <NeedsYou
            all={show === 'needs'}
            notes={notes}
            onNote={(text) => setNotes((now) => [text, ...now].slice(0, 5))}
            invited={invited}
            onInvited={(made) => setInvited((now) => [made, ...now])}
          />
        )}
        {show !== 'needs' && <ForYou show={show} titled={show === 'all' && waiting > 0} />}
      </div>
    </Page>
  )
}

function ForYou({ show, titled }: { show: Exclude<Show, 'needs'>; titled: boolean }) {
  const kind = show === 'all' ? undefined : show === 'mentions' ? 'mention' : 'thread'
  const found = useInfiniteQuery({
    queryKey: [...activityKey, kind ?? 'all'],
    queryFn: ({ pageParam }) => fetchActivity(kind, pageParam),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => (last.page.more ? pages.reduce((n, p) => n + p.items.length, 0) : undefined),
  })
  const rooms = useQuery({ queryKey: roomKeys.joined, queryFn: fetchJoinedRooms })
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs })
  const places = new Map([...(rooms.data ?? []), ...(dms.data ?? [])].map((r) => [r.id, r]))
  // One that got a reply meanwhile may come in two pages.
  const items = [...new Map(found.data?.pages.flatMap((p) => p.items).map((a) => [`${a.kind}:${a.message.id}`, a])).entries()]
  const [nothing, why] = EMPTY[show]

  return (
    <section aria-label="For you">
      {titled && <h2 className="px-5 pt-6 pb-1 text-[13px] font-medium text-faint">For you</h2>}
      <div className="px-5">
        <FormError error={found.error} />
      </div>
      {found.isPending && (
        <p role="status" className="px-5 py-4 text-muted-foreground">
          Loading…
        </p>
      )}
      {found.isSuccess && items.length === 0 && (
        <div className="px-5 py-5">
          <p className="font-semibold">{nothing}</p>
          <p className="text-muted-foreground">{why}</p>
        </div>
      )}
      <ul aria-label="Said to you">
        {items.map(([key, item]) => (
          <Said key={key} item={item} room={places.get(item.message.room_id)} />
        ))}
      </ul>
      {found.hasNextPage && (
        <div className="px-5 pt-4">
          <Button variant="outline" size="sm" disabled={found.isFetchingNextPage} onClick={() => void found.fetchNextPage()}>
            Load more
          </Button>
        </div>
      )}
    </section>
  )
}

const names = new Intl.ListFormat('en-GB')
const filesOf = (count: number) => (count === 1 ? 'Sent a file' : `Sent ${count} files`)

/** Someone who called the caller, or the last thing said in a thread of theirs. */
function Said({ item: { kind, unread, message }, room }: { item: Activity; room?: Room }) {
  const me = useAuth().me?.user.id
  const direct = room?.kind === 'dm'
  const speaks = useCalled(message.room_id, direct)
  // Here an agent of the caller is itself: "You" would be who reads.
  const called = (a: Message['author']) => (a.kind === 'agent' && a.user_id === me ? { name: nameOf(a), asPerson: false, says: nameOf(a) } : speaks(a))
  const thread = kind === 'thread' ? message.thread : undefined
  const author = thread?.authors[0] ?? message.author
  const { name, asPerson, says } = called(author)
  // The caller goes last: "Ro and you".
  const who = [...new Set((thread?.authors ?? [message.author]).map((a) => called(a).says))].sort((a, b) => Number(a === 'You') - Number(b === 'You'))
  const text = thread
    ? plain(thread.last.text) || (thread.last.files ? filesOf(thread.last.files) : '')
    : plain(message.body) || (message.files?.length ? filesOf(message.files.length) : '')
  const place = room ? pathOf(room) : `/rooms/${message.room_id}`
  const root = kind === 'thread' ? message.id : message.thread_id
  const Icon = kind === 'thread' ? MessageSquareReply : AtSign

  return (
    <li>
      <Link to={`${place}?${root ? `thread=${root}` : `at=${message.id}`}`} className="flex gap-3 border-b px-5 py-3 hover:bg-hover active:bg-selected">
        <Avatar user={author.user_id} agent={author.workspace_id} name={name} kind={asPerson ? 'person' : author.kind} size={36} />
        <span className="min-w-0 flex-1">
          <span className="flex items-center gap-2">
            <span className={cn('min-w-0 flex-1 truncate', unread ? 'font-semibold' : 'text-muted-foreground')}>
              {who.length > 1 ? names.format(who.map((w) => (w === 'You' ? 'you' : w))) : who[0]}
            </span>
            <Brief at={thread?.last.created_at ?? message.created_at} />
            {unread && <i role="img" aria-label="Unread" className="size-2 shrink-0 rounded-full bg-unread" />}
          </span>
          <span className={cn('line-clamp-2 break-words', !unread && 'text-muted-foreground')}>
            {thread && says === 'You' && who.length > 1 && 'You: '}
            {piecesOf(text, thread ? [] : message.mentions).map((p, i) =>
              p.mention ? (
                <span key={i} className={cn('rounded-[3px] px-0.5 text-link', p.mention.user_id === me && !p.mention.workspace_id && 'bg-link-soft font-medium')}>
                  {p.text}
                </span>
              ) : (
                p.text
              ),
            )}
          </span>
          <span className="mt-1 flex items-center gap-1 text-xs text-faint">
            <Icon className="size-[13px] shrink-0" aria-hidden />
            <span className="min-w-0 truncate">
              {kind === 'thread' ? 'Thread' : 'Mention'} {direct ? 'with' : 'in'}{' '}
              <b className="font-medium text-muted-foreground">{room ? (direct ? titleOf(room) : `#${room.slug}`) : '…'}</b>
            </span>
          </span>
        </span>
      </Link>
    </li>
  )
}
