import { useQuery } from '@tanstack/react-query'
import { Check, CheckCheck, Clock, Pause, X, type LucideIcon } from 'lucide-react'

import { fetchEveryMember, fetchReceipts, type Message, type Receipt } from '@/lib/api'
import { firstName } from '@/lib/agents'
import { roomKeys } from '@/lib/rooms'
import { cn } from '@/lib/utils'

const SAID: Record<Receipt['state'], { icon: LucideIcon; text: (owner: string) => string; attention?: boolean }> = {
  waiting: { icon: Clock, text: (owner) => `Waiting for ${owner}’s permission`, attention: true },
  held: { icon: Pause, text: () => 'Held: it is paused', attention: true },
  queued: { icon: Check, text: () => 'Queued' },
  delivered: { icon: CheckCheck, text: () => 'Notified' },
  acked: { icon: CheckCheck, text: () => 'Handled' },
  denied: { icon: X, text: () => 'Not let through' },
}

const settled = (r: Receipt) => r.state === 'acked' || r.state === 'denied'

/**
 * What became of a message of the caller's in each agent's inbox. Nothing
 * says when an agent reads it, so it asks again until every agent has.
 */
export function Receipts({ message }: { message: Message }) {
  const receipts = useQuery({
    queryKey: ['receipts', message.room_id, message.id, message.rev],
    queryFn: () => fetchReceipts(message.room_id, message.id),
    refetchInterval: (q) => (q.state.data?.every(settled) ? false : 15_000),
  })
  const members = useQuery({
    queryKey: roomKeys.everyMember(message.room_id),
    queryFn: () => fetchEveryMember(message.room_id),
    enabled: !!receipts.data?.some((r) => r.state === 'waiting'),
  })
  const items = receipts.data ?? []
  if (items.length === 0) return null

  const ownerOf = (r: Receipt) => {
    const agent = members.data?.find((m) => m.kind === 'agent' && m.workspace_id === r.agent.workspace_id)
    const owner = agent && members.data?.find((m) => m.kind === 'person' && m.user_id === agent.user_id)
    return firstName(owner?.name || owner?.handle || 'its owner')
  }

  return (
    <ul aria-label="What became of it" className="mt-0.5 flex flex-wrap gap-x-3 text-xs text-faint">
      {items.map((r) => {
        const said = SAID[r.state]
        const Icon = said.icon
        return (
          <li key={r.agent.workspace_id} className={cn('flex items-center gap-1', said.attention && 'text-attention')}>
            <Icon className="size-3.5" aria-hidden />
            {items.length > 1 && `${r.agent.name || r.agent.handle}: `}
            {said.text(ownerOf(r))}
          </li>
        )
      })}
    </ul>
  )
}
