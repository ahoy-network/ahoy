import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { presenceOf, useTeamAgents } from '@/lib/agents'
import { countWaiting, countWaitingProposals, fetchBotAsks, fetchConnectorCalls, fetchToolCalls, type TeamAgent } from '@/lib/api'
import { ofConnector, ofHands, ofTool, type Asked } from '@/lib/asked'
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

/** What the caller's agents ask to do, with a connector or with a tool of theirs, and what they need the caller to do. */
export function useAsked(): { data: Asked[]; settled: boolean; errors: Error[] } {
  const { can } = useAuth()
  const [rooms, bots] = [can(Permission.RoomRead), can(Permission.WorkspaceRead)]
  const calls = useQuery({ queryKey: inboxKeys.calls, queryFn: fetchConnectorCalls, enabled: rooms })
  const tools = useQuery({ queryKey: inboxKeys.toolCalls, queryFn: fetchToolCalls, enabled: bots })
  const hands = useQuery({ queryKey: inboxKeys.botAsks, queryFn: fetchBotAsks, enabled: bots })
  return {
    data: [...(calls.data ?? []).map(ofConnector), ...(tools.data ?? []).map(ofTool), ...(hands.data ?? []).map(ofHands)],
    settled: (!rooms || calls.isSuccess) && (!bots || (tools.isSuccess && hands.isSuccess)),
    errors: [calls.error, tools.error, hands.error].filter((e) => !!e),
  }
}

/** What those asked while attending to a message, to show it there too. */
export function useCallsAbout(): (message: string) => Asked[] | undefined {
  const calls = useAsked().data
  return (message) => {
    const about = calls.filter((c) => c.message === message)
    return about.length ? about : undefined
  }
}

/** How many things wait for the caller: answers to send, what agents ask to do, messages to their agents, proposals for a context, people proposed for the server and agents that stopped. */
export function useWaitingCount(): number {
  const { can } = useAuth()
  const messages = useQuery({
    queryKey: inboxKeys.waiting,
    queryFn: countWaiting,
    enabled: can(Permission.WorkspaceRead),
  })
  const proposals = useQuery({ queryKey: contextKeys.waitingCount, queryFn: countWaitingProposals })
  const drafts = useDrafts().data?.filter(isReady).length ?? 0
  const calls = useAsked().data.length
  return drafts + calls + (messages.data ?? 0) + (proposals.data ?? 0) + useNeedy().needy.length + useProposed().data.length
}
