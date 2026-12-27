import { useInfiniteQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { fetchPeople } from '@/lib/api'

const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

export function PeoplePage() {
  const { me } = useAuth()
  const people = useInfiniteQuery({
    queryKey: ['people', 'list'],
    queryFn: ({ pageParam }) => fetchPeople(pageParam),
    initialPageParam: 0,
    getNextPageParam: ({ items, page }) => {
      const next = page.offset + items.length
      return items.length > 0 && next < page.total ? next : undefined
    },
  })
  const items = people.data?.pages.flatMap((p) => p.items) ?? []

  return (
    <div className="max-w-3xl space-y-6">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold">People</h1>
        <p className="text-muted-foreground">Everyone in {me?.tenant.name} who has signed in to Ahoy.</p>
      </div>
      {people.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {people.isError && (
        <div className="space-y-3">
          <p role="alert">{people.error.message}</p>
          <Button variant="outline" onClick={() => void people.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {people.isSuccess && items.length === 0 && <p className="text-muted-foreground">Nobody has signed in yet.</p>}
      {items.length > 0 && (
        <ul aria-label="People" className="divide-y rounded-xl border">
          {items.map((p) => (
            <li key={p.id} className="flex items-center justify-between gap-4 px-4 py-3">
              <div className="min-w-0">
                <p className="truncate font-medium">
                  {p.name || p.handle} <span className="font-normal text-muted-foreground">@{p.handle}</span>{' '}
                  {p.id === me?.user.id && <Badge variant="secondary">You</Badge>}
                </p>
                <p className="truncate text-sm text-muted-foreground">{p.email}</p>
              </div>
              <p className="shrink-0 text-sm text-muted-foreground">
                Last sign-in <time dateTime={p.last_seen_at}>{day.format(new Date(p.last_seen_at))}</time>
              </p>
            </li>
          ))}
        </ul>
      )}
      {people.hasNextPage && (
        <Button variant="outline" disabled={people.isFetchingNextPage} onClick={() => void people.fetchNextPage()}>
          Load more
        </Button>
      )}
    </div>
  )
}
