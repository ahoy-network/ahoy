import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { fetchDMs, fetchLatest, fetchUnread, type Latest, type Room, type Unread } from '@/lib/api'
import { useEveryone } from '@/lib/agents'
import { arrange } from '@/lib/exchanges'
import { hereOf } from '@/lib/people'
import { Permission } from '@/lib/permissions'
import { isBot, latestKey, othersIn, ownAgentIn, roomKeys, unreadKey } from '@/lib/rooms'

export interface Talk {
  dm: Room
  unread: number
  last?: Latest
}

/** The direct messages with people, bots and agents of others: those of the caller are in Home. */
function talksOf(dms: Room[], unread: Unread[], me: string): Talk[] {
  const count = new Map(unread.map((u) => [u.room_id, u.messages]))
  return arrange(dms).direct.flatMap(({ dm, agents }) => {
    const own = dm && ownAgentIn(dm, me)
    if (!dm || (own && !isBot(own))) return []
    return [{ dm, unread: [dm, ...agents].reduce((n, r) => n + (count.get(r.id) ?? 0), 0) }]
  })
}

function useFound() {
  const { me, can } = useAuth()
  const enabled = can(Permission.RoomRead)
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs, enabled })
  const unread = useQuery({ queryKey: unreadKey, queryFn: fetchUnread, enabled })
  return { dms, talks: talksOf(dms.data ?? [], unread.data ?? [], me?.user.id ?? '') }
}

/** The number of the messages in the bar. */
export const useTalksUnread = () => useFound().talks.reduce((n, t) => n + t.unread, 0)

/** The direct messages with the last thing said in each, from the newest. */
export function useTalks() {
  const { dms, talks } = useFound()
  const latest = useQuery({ queryKey: latestKey, queryFn: fetchLatest })
  const last = new Map(latest.data?.map((l) => [l.room_id, l]))
  const at = (t: Talk) => Date.parse(t.last?.last.created_at ?? t.dm.created_at)
  return {
    talks: talks.map((t) => ({ ...t, last: last.get(t.dm.id) })).sort((a, b) => at(b) - at(a)),
    // In another order for a moment, one would press what one did not mean.
    loading: dms.isPending || latest.isPending,
    error: dms.error,
  }
}

/** Whether the only person of a direct message has Ahoy open. Of several, or of an agent, it would not say who. */
export function usePresenceIn(dm: Room) {
  const everyone = useEveryone().data
  const [first, ...more] = othersIn(dm)
  return hereOf(everyone?.find((p) => first?.kind === 'person' && !more.length && p.id === first.user_id))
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
