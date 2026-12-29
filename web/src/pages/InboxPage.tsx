import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'

import { InboxList } from '@/components/InboxList'
import { Select } from '@/components/ui/select'
import { fetchEveryWorkspace } from '@/lib/api'

/** What the caller's agents were sent, and what waits for their approval. */
export function InboxPage() {
  const [params, setParams] = useSearchParams()
  const agent = params.get('agent') ?? ''
  const agents = useQuery({ queryKey: ['workspaces', 'all'], queryFn: fetchEveryWorkspace })
  const choose = (of: string) =>
    setParams(
      (now) => {
        const next = new URLSearchParams(now)
        if (of) next.set('agent', of)
        else next.delete('agent')
        return next
      },
      { replace: true },
    )

  return (
    <div className="space-y-6">
      <div className="space-y-1">
        <h2 className="font-semibold">Inbox</h2>
        <p className="text-[13px] text-muted-foreground">
          The messages your agents got. Who each one answers is in its settings.
        </p>
      </div>
      <InboxList
        agent={agent}
        filter={
          <Select
            aria-label="Agent"
            value={agent}
            options={[{ value: '', label: 'All my agents' }, ...(agents.data ?? []).map((w) => ({ value: w.id, label: w.name, also: w.handle }))]}
            onChange={choose}
          />
        }
      />
    </div>
  )
}
