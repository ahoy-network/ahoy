import { useQuery } from '@tanstack/react-query'

import { fetchAgentSessions } from '@/lib/api'

export const agentSessionsKey = ['agent-sessions'] as const

/**
 * Which agents of the caller are connected. A session that goes silent sends no
 * notice, so it also asks from time to time while the page is visible.
 */
export function useAgentSessions() {
  return useQuery({ queryKey: agentSessionsKey, queryFn: fetchAgentSessions, refetchInterval: 30_000 })
}
