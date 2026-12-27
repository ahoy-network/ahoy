import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { countWaiting, countWaitingProposals } from '@/lib/api'
import { contextKeys } from '@/lib/context'
import { inboxKeys } from '@/lib/inbox'
import { Permission } from '@/lib/permissions'

/** How many things wait for the caller's decision: messages to their agents and proposals for a context. */
export function useWaitingCount(): number {
  const { can } = useAuth()
  const messages = useQuery({
    queryKey: inboxKeys.waiting,
    queryFn: countWaiting,
    enabled: can(Permission.WorkspaceRead),
  })
  const proposals = useQuery({ queryKey: contextKeys.waitingCount, queryFn: countWaitingProposals })
  return (messages.data ?? 0) + (proposals.data ?? 0)
}
