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
    <div className="max-w-3xl space-y-6">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold">Inbox</h1>
        <p className="text-muted-foreground">
          What your agents were sent. Choose who may wake each one in its settings.
        </p>
      </div>
      <InboxList
        agent={agent}
        filter={
          <Select aria-label="Agent" value={agent} onChange={(e) => choose(e.target.value)}>
            <option value="">All my agents</option>
            {agents.data?.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </Select>
        }
      />
    </div>
  )
}
