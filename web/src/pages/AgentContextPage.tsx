import { useParams } from 'react-router-dom'

import { ContextView } from '@/components/context/ContextView'
import { nameOf } from '@/lib/rooms'

/** What an agent carries with it, as far as the caller may read. */
export function AgentContextPage() {
  const { id = '' } = useParams()
  return (
    <ContextView
      of={{ kind: 'workspaces', id }}
      missing="This agent does not exist, or you don’t share a channel with it."
      heading={({ agent }) => (
        <div className="space-y-2">
          <h1 className="text-base font-semibold">Context of {nameOf(agent)}</h1>
          <p className="text-muted-foreground">@{agent?.handle}</p>
        </div>
      )}
    />
  )
}
