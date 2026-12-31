import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { fetchDMs, fetchLatest, fetchUnread, type Latest, type Room, type Unread } from '@/lib/api'
import { presenceOf, useEveryone, useTeamAgents, type Presence } from '@/lib/agents'
import { arrange } from '@/lib/exchanges'
import { hereOf } from '@/lib/people'
import { Permission } from '@/lib/permissions'
import { isBot, latestKey, onlyIn, othersIn, ownAgentIn, roomKeys, unreadKey } from '@/lib/rooms'

export interface Talk {
  dm: Room
  unread: number
  last?: Latest
}

/** Each direct message, with what is unread in it and in what agents say to each other there. */
function talksOf(dms: Room[], unread: Unread[]): Talk[] {
  const count = new Map(unread.map((u) => [u.room_id, u.messages]))
  const { direct, ofAgent } = arrange(dms)
  return direct.flatMap(({ dm, agents }) => {
    if (!dm) return []
    const inside = [dm, ...agents, ...(ofAgent.get(onlyIn(dm)?.workspace_id ?? '') ?? [])]
    return [{ dm, unread: inside.reduce((n, r) => n + (count.get(r.id) ?? 0), 0) }]
  })
}

function useFound() {
  const { can } = useAuth()
  const enabled = can(Permission.RoomRead)
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs, enabled })
  const unread = useQuery({ queryKey: unreadKey, queryFn: fetchUnread, enabled })
  return { dms, talks: talksOf(dms.data ?? [], unread.data ?? []) }
}

/** The number of the messages in the bar. */
export const useTalksUnread = () => useFound().talks.reduce((n, t) => n + t.unread, 0)

/** The direct messages with the last thing said in each, from the newest. An agent of the caller's that nobody wrote to is only in Home. */
export function useTalks() {
  const me = useAuth().me?.user.id ?? ''
  const { dms, talks } = useFound()
  const latest = useQuery({ queryKey: latestKey, queryFn: fetchLatest })
  const last = new Map(latest.data?.map((l) => [l.room_id, l]))
  const at = (t: Talk) => Date.parse(t.last?.last.created_at ?? t.dm.created_at)
  return {
    talks: talks
      .map((t) => ({ ...t, last: last.get(t.dm.id) }))
      .filter((t) => {
        const own = ownAgentIn(t.dm, me)
        return t.last || t.unread > 0 || !own || isBot(own)
      })
      .sort((a, b) => at(b) - at(a)),
    // In another order for a moment, one would press what one did not mean.
    loading: dms.isPending || latest.isPending,
    error: dms.error,
  }
}

/** How the only one in a direct message is. Of several it would not say who, and of who hides it nothing is known. */
export function usePresenceIn(dm: Room): Presence | undefined {
  const everyone = useEveryone().data
  const agents = useTeamAgents().data
  const [only, ...more] = othersIn(dm)
  if (!only || more.length) return undefined
  if (only.kind === 'agent') {
    const agent = agents?.find((a) => a.id === only.workspace_id)
    return agent && presenceOf(agent)
  }
  const person = everyone?.find((p) => p.id === only.user_id)
  return person?.online || person?.seen_at ? hereOf(person) : undefined
}

const DAY = 86_400_000

/** The time of today, the day of this week, or the date. */
export function whenOf(iso: string, now = Date.now()): string {
  const at = new Date(iso)
  const midnight = new Date(now).setHours(0, 0, 0, 0)
  if (at.getTime() >= midnight) return at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
  const days = Math.round((midnight - new Date(iso).setHours(0, 0, 0, 0)) / DAY)
  if (days === 1) return 'Yesterday'
  if (days < 7) return at.toLocaleDateString('en', { weekday: 'long' })
  const year = at.getFullYear() === new Date(now).getFullYear() ? undefined : 'numeric'
  return at.toLocaleDateString('en', { month: 'short', day: 'numeric', year })
}
