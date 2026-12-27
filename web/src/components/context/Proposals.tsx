import { useMutation } from '@tanstack/react-query'

import { ConfirmButton } from '@/components/ConfirmButton'
import { Diff } from '@/components/context/Diff'
import { useProposals, useRefresh } from '@/components/context/hooks'
import { SignedBy } from '@/components/context/SignedBy'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Button } from '@/components/ui/button'
import {
  approveContextProposal,
  rejectContextProposal,
  type ContextOf,
  type ContextProposal,
  type ContextVersion,
} from '@/lib/api'
import { SECTIONS } from '@/lib/context'

/** What agents want the context to say, against what it says now. */
export function Proposals({ of, sections, canDecide }: { of: ContextOf; sections: ContextVersion[]; canDecide: boolean }) {
  const { query, total } = useProposals(of)
  if (total === 0 && !query.isError) return null
  return (
    <section aria-label="Waiting for approval" className="space-y-3">
      <div>
        <h2 className="text-lg font-semibold">Waiting for approval</h2>
        <p className="text-sm text-muted-foreground">
          What agents want to write here. The context stays as it is until a person approves it.
        </p>
      </div>
      <PagedList query={query} label="Proposals" empty="Nothing is waiting.">
        {(p) => {
          const current = sections.find((s) => s.section === p.section)
          return current && <Row of={of} proposal={p} current={current} canDecide={canDecide} />
        }}
      </PagedList>
    </section>
  )
}

function Row({
  of,
  proposal,
  current,
  canDecide,
}: {
  of: ContextOf
  proposal: ContextProposal
  current: ContextVersion
  canDecide: boolean
}) {
  const refresh = useRefresh(of)
  const { title } = SECTIONS[proposal.section]
  // On a refusal, someone else may have decided or written meanwhile.
  const approve = useMutation({
    mutationFn: () => approveContextProposal(of, proposal.id, current.version),
    onSuccess: refresh,
    onError: () => refresh(),
  })
  const reject = useMutation({
    mutationFn: () => rejectContextProposal(of, proposal.id),
    onSettled: () => refresh(),
  })
  const busy = approve.isPending || reject.isPending

  return (
    <>
      <div className="min-w-0">
        <h3 className="text-sm font-medium">{title}</h3>
        <SignedBy version={proposal} />
      </div>
      {canDecide && (
        <div className="flex gap-2">
          <Button size="sm" aria-label={`Approve ${title}`} disabled={busy} onClick={() => approve.mutate()}>
            Approve
          </Button>
          <ConfirmButton
            label="Reject"
            question="Throw away what it proposes?"
            disabled={busy}
            onConfirm={() => reject.mutate()}
          />
        </div>
      )}
      <div className="w-full space-y-2">
        {proposal.base_version < current.version && (
          <p className="text-sm text-muted-foreground">
            The section has changed since this was written. Approving would do this to its text of now.
          </p>
        )}
        <Diff label={`What it changes in ${title}`} from={current.body} to={proposal.body} />
        <FormError error={approve.error ?? reject.error} />
      </div>
    </>
  )
}
