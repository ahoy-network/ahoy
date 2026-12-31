import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'

import { Avatar } from '@/components/Avatar'
import { ThreadLine } from '@/components/conversation/ThreadLine'
import { FormError } from '@/components/Field'
import { Page } from '@/components/Page'
import { Button } from '@/components/ui/button'
import { fetchDMs, fetchJoinedRooms, fetchThreads, readThreads, type Message, type Room } from '@/lib/api'
import { useCalled } from '@/lib/called'
import { plain } from '@/lib/markdown'
import { useNarrow } from '@/lib/media'
import { pathOf, roomKeys, threadsKey, titleOf } from '@/lib/rooms'
import { useLive } from '@/live/context'

/** The threads where the caller, or an agent of theirs, takes part. */
export function ThreadsPage() {
  const { sawThreads } = useLive()
  const narrow = useNarrow()
  const threads = useInfiniteQuery({
    queryKey: threadsKey,
    queryFn: ({ pageParam }) => fetchThreads(pageParam),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => (last.page.more ? pages.reduce((n, p) => n + p.items.length, 0) : undefined),
  })
  const rooms = useQuery({ queryKey: roomKeys.joined, queryFn: fetchJoinedRooms })
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs })
  const read = useMutation({ mutationFn: readThreads, onSuccess: sawThreads })
  const places = new Map([...(rooms.data ?? []), ...(dms.data ?? [])].map((r) => [r.id, r]))
  // One that got a reply meanwhile may come in two pages.
  const items = [...new Map(threads.data?.pages.flatMap((p) => p.items).map((m) => [m.id, m])).values()]

  return (
    <Page
      title="Threads"
      about={narrow ? undefined : 'Where you or your agents take part.'}
      wide
      actions={
        items.some((m) => m.thread?.unread) && (
          <Button variant="outline" size="sm" disabled={read.isPending} onClick={() => read.mutate()}>
            Mark all as read
          </Button>
        )
      }
    >
      <div className="mx-auto w-full max-w-[840px] pb-12">
        <div className="px-5">
          <FormError error={read.error ?? threads.error} />
        </div>
        {threads.isPending && (
          <p role="status" className="px-5 py-4 text-muted-foreground">
            Loading…
          </p>
        )}
        {threads.isSuccess && items.length === 0 && (
          <div className="px-5 py-6">
            <p className="font-semibold">No threads yet</p>
            <p className="text-muted-foreground">Reply to a message and it will be here.</p>
          </div>
        )}
        <ul aria-label="Threads">
          {items.map((m) => (
            <Row key={m.id} message={m} room={places.get(m.room_id)} />
          ))}
        </ul>
        {threads.hasNextPage && (
          <div className="px-5 py-4">
            <Button variant="outline" size="sm" disabled={threads.isFetchingNextPage} onClick={() => void threads.fetchNextPage()}>
              Load more
            </Button>
          </div>
        )}
      </div>
    </Page>
  )
}

function Row({ message, room }: { message: Message; room?: Room }) {
  const direct = room?.kind === 'dm'
  const called = useCalled(message.room_id, direct)
  const { name, says, asPerson } = called(message.author)
  const { author, files } = message
  const text = message.deleted_at ? 'This message was deleted.' : plain(message.body) || (files?.length ? files.map((f) => f.name).join(', ') : '')
  return (
    <li className="border-b px-5 py-3">
      <p className="mb-1.5 truncate text-xs font-medium text-faint">{room ? (direct ? titleOf(room) : `#${room.slug}`) : '…'}</p>
      <div className="flex gap-2.5">
        <Avatar user={author.user_id} agent={author.workspace_id} name={name} kind={asPerson ? 'person' : author.kind} />
        <div className="min-w-0 flex-1">
          <p className="truncate font-semibold">{says}</p>
          <p className="line-clamp-2 break-words text-muted-foreground">{text}</p>
          <ThreadLine message={message} to={`${room ? pathOf(room) : `/rooms/${message.room_id}`}?thread=${message.id}`} apart={direct} />
        </div>
      </div>
    </li>
  )
}
