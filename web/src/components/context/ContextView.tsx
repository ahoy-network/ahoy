import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { Proposals } from '@/components/context/Proposals'
import { Section } from '@/components/context/Section'
import { Button } from '@/components/ui/button'
import { ApiError, fetchContext, type ContextDocument, type ContextOf } from '@/lib/api'
import { contextKeys } from '@/lib/context'
import { Permission } from '@/lib/permissions'

/** The context of a room or an agent, under its heading. */
export function ContextView({
  of,
  missing,
  heading,
}: {
  of: ContextOf
  /** What to say when the caller cannot see it. */
  missing: string
  heading: (doc: ContextDocument) => React.ReactNode
}) {
  const { can } = useAuth()
  const doc = useQuery({ queryKey: contextKeys.document(of), queryFn: () => fetchContext(of) })
  const gone = doc.error instanceof ApiError && doc.error.status === 404

  // What is on screen stays there while the server cannot be reached.
  if (doc.data && !gone) {
    const canEdit = can(Permission.ContextWrite) && doc.data.actions.includes('edit')
    const canDecide = can(Permission.ContextWrite) && doc.data.actions.includes('decide')
    return (
      <div className="max-w-3xl space-y-6">
        {heading(doc.data)}
        {of.kind === 'rooms' && <Proposals of={of} sections={doc.data.sections} canDecide={canDecide} />}
        {doc.data.sections.map((s) => (
          <Section key={`${of.id}/${s.section}`} of={of} current={s} canEdit={canEdit} />
        ))}
      </div>
    )
  }
  if (doc.isPending) {
    return (
      <p role="status" className="text-muted-foreground">
        Loading…
      </p>
    )
  }
  return (
    <div className="space-y-3">
      <p role="alert">{gone ? missing : doc.error?.message}</p>
      {!gone && (
        <Button variant="outline" onClick={() => void doc.refetch()}>
          Try again
        </Button>
      )}
    </div>
  )
}
