import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'

import { ConversationView } from '@/components/conversation/ConversationView'
import { Button } from '@/components/ui/button'
import { ApiError, fetchRoom, openDM, type Room } from '@/lib/api'
import { roomKeys } from '@/lib/rooms'

/** The conversation with an agent of the caller's, opened the first time it is asked for. */
export function AgentPage() {
  const { id = '' } = useParams()
  // Kept out of the rooms' keys: a notice about rooms must not open it again.
  const opened = useQuery({ queryKey: ['agent-dm', id], queryFn: () => openDM({ workspace_id: id }), staleTime: Infinity })
  const failed = opened.error
  const missing = failed instanceof ApiError && failed.status === 404

  if (opened.data) return <Opened dm={opened.data} />
  if (opened.isPending) {
    return (
      <p role="status" className="p-8 text-muted-foreground">
        Loading…
      </p>
    )
  }
  return (
    <div className="space-y-3 p-8">
      <p role="alert">{missing ? 'This agent does not exist, or you can’t reach it.' : failed?.message}</p>
      {missing ? (
        <Button asChild variant="outline">
          <Link to="/team">See the team</Link>
        </Button>
      ) : (
        <Button variant="outline" onClick={() => void opened.refetch()}>
          Try again
        </Button>
      )}
    </div>
  )
}

function Opened({ dm }: { dm: Room }) {
  const room = useQuery({ queryKey: roomKeys.detail(dm.id), queryFn: () => fetchRoom(dm.id), initialData: dm })
  return <ConversationView key={dm.id} room={room.data} />
}
