import { Button } from '@/components/ui/button'
import type { PagedQuery } from '@/lib/paged'

/** A paginated list with its loading, error and empty states. */
export function PagedList<T extends { id: string }>({
  query,
  label,
  empty,
  children,
}: {
  query: PagedQuery<T>
  label: string
  empty: string
  children: (item: T) => React.ReactNode
}) {
  const items = query.data?.pages.flatMap((p) => p.items) ?? []

  return (
    <div className="space-y-3">
      {query.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {query.isError && (
        <div className="space-y-3">
          <p role="alert">{query.error.message}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {query.isSuccess && items.length === 0 && <p className="text-muted-foreground">{empty}</p>}
      {items.length > 0 && (
        <ul aria-label={label} className="divide-y rounded-lg border">
          {items.map((item) => (
            <li key={item.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3">
              {children(item)}
            </li>
          ))}
        </ul>
      )}
      {query.hasNextPage && (
        <Button variant="outline" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
          Load more
        </Button>
      )}
    </div>
  )
}
