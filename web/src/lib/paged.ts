import { useInfiniteQuery, type QueryKey } from '@tanstack/react-query'

import type { Paginated } from '@/lib/api'

/** Loads a paginated list page by page. */
export function usePaged<T>(queryKey: QueryKey, fetchPage: (offset: number) => Promise<Paginated<T>>, enabled = true) {
  return useInfiniteQuery({
    queryKey,
    enabled,
    queryFn: ({ pageParam }) => fetchPage(pageParam),
    initialPageParam: 0,
    getNextPageParam: ({ items, page }: Paginated<T>) => {
      const next = page.offset + items.length
      return items.length > 0 && next < page.total ? next : undefined
    },
  })
}

export type PagedQuery<T> = ReturnType<typeof usePaged<T>>
