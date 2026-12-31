import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { presenceOf, useTeamAgents } from '@/lib/agents'
import { countWaiting, countWaitingProposals, fetchConnectorCalls, type ConnectorCall, type TeamAgent } from '@/lib/api'
import { contextKeys } from '@/lib/context'
import { isReady, useDrafts } from '@/lib/drafts'
import { useProposed } from '@/lib/invitations'
import { inboxKeys } from '@/lib/inbox'
import { Permission } from '@/lib/permissions'

/** The caller's agents that stopped until the caller allows or answers something in their program. */
export function useNeedy(): { needy: TeamAgent[]; settled: boolean; error: Error | null } {
  const { can } = useAuth()
  const asks = can(Permission.RoomRead)
  const agents = useTeamAgents(asks)
  return {
    needy: agents.data?.filter((a) => a.mine && presenceOf(a) === 'waiting') ?? [],
    settled: !asks || agents.isSuccess,
    error: agents.error,
  }
}

/** What the caller's agents ask connectors to do. */
export function useConnectorCalls() {
  const { can } = useAuth()
  return useQuery({ queryKey: inboxKeys.calls, queryFn: fetchConnectorCalls, enabled: can(Permission.RoomRead) })
}

/** What those asked while attending to a message, to show it there too. */
export function useCallsAbout(): (message: string) => ConnectorCall[] | undefined {
  const calls = useConnectorCalls().data
  return (message) => {
    const about = calls?.filter((c) => c.attends?.message_id === message)
    return about?.length ? about : undefined
  }
}

/** How many things wait for the caller: answers to send, what agents ask connectors to do, messages to their agents, proposals for a context, people proposed for the server and agents that stopped. */
export function useWaitingCount(): number {
  const { can } = useAuth()
  const messages = useQuery({
    queryKey: inboxKeys.waiting,
    queryFn: countWaiting,
    enabled: can(Permission.WorkspaceRead),
  })
  const proposals = useQuery({ queryKey: contextKeys.waitingCount, queryFn: countWaitingProposals })
  const drafts = useDrafts().data?.filter(isReady).length ?? 0
  const calls = useConnectorCalls().data?.length ?? 0
  return drafts + calls + (messages.data ?? 0) + (proposals.data ?? 0) + useNeedy().needy.length + useProposed().data.length
}
