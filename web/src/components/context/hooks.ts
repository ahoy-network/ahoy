import { useQueryClient } from '@tanstack/react-query'

import { fetchContextProposals, type ContextDocument, type ContextOf, type ContextVersion } from '@/lib/api'
import { contextKeys } from '@/lib/context'
import { usePaged } from '@/lib/paged'

/** Asks for a context again, showing at once the version just written, if any. */
export function useRefresh(of: ContextOf) {
  const client = useQueryClient()
  return (now?: ContextVersion) => {
    if (now) {
      client.setQueryData<ContextDocument>(
        contextKeys.document(of),
        (doc) =>
          doc && {
            ...doc,
            sections: doc.sections.map((s) => (s.section === now.section && s.version < now.version ? now : s)),
          },
      )
    }
    void client.invalidateQueries({ queryKey: contextKeys.all })
  }
}

/** What agents propose for a context, and how many there are. */
export function useProposals(of: ContextOf) {
  const query = usePaged(contextKeys.proposals(of), (offset) => fetchContextProposals(of, offset))
  return { query, total: query.data?.pages.at(-1)?.page.total ?? 0 }
}
