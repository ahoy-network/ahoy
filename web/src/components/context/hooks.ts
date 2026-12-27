import { useMutation, useQueryClient } from '@tanstack/react-query'

import {
  approveContextProposal,
  fetchContextProposals,
  rejectContextProposal,
  type ContextDocument,
  type ContextOf,
  type ContextProposal,
  type ContextVersion,
} from '@/lib/api'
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

/**
 * Approves or rejects a proposal against the current version. On a refusal,
 * someone else may have decided or written meanwhile, so it asks again too.
 */
export function useDecide(
  of: ContextOf,
  proposal: ContextProposal,
  current: ContextVersion | undefined,
  done?: (approved: boolean) => void,
) {
  const refresh = useRefresh(of)
  const approve = useMutation({
    mutationFn: () => approveContextProposal(of, proposal.id, current?.version ?? 0),
    onSuccess: (now) => {
      done?.(true)
      refresh(now)
    },
    onError: () => refresh(),
  })
  const reject = useMutation({
    mutationFn: () => rejectContextProposal(of, proposal.id),
    onSuccess: () => done?.(false),
    onSettled: () => refresh(),
  })
  return { approve, reject, busy: approve.isPending || reject.isPending, error: approve.error ?? reject.error }
}
