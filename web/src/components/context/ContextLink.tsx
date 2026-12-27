import { FileText } from 'lucide-react'
import { Link } from 'react-router-dom'

import { useProposals } from '@/components/context/hooks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import type { Room } from '@/lib/api'
import { pathOf } from '@/lib/rooms'

/** The way to the context of a room, with how much waits there for a person. */
export function ContextLink({ room }: { room: Room }) {
  const { total } = useProposals({ kind: 'rooms', id: room.id })
  return (
    <Button asChild variant="outline" size="sm">
      <Link to={`${pathOf(room)}/context`}>
        <FileText aria-hidden />
        Context{' '}
        {total > 0 && <Badge variant="secondary">{total} to approve</Badge>}
      </Link>
    </Button>
  )
}
