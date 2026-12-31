import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { fetchUnread } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { unreadKey } from '@/lib/rooms'
import { useWaitingCount } from '@/lib/waiting'

const MINUTE = 60_000
const HOUR = 60 * MINUTE

/** "5m", "3h", "Yesterday" or "Dec 3", from a moment in the past. */
export function brief(iso: string, now = Date.now()): string {
  const at = new Date(iso)
  const gone = now - at.getTime()
  if (gone < MINUTE) return 'now'
  if (gone < HOUR) return `${Math.floor(gone / MINUTE)}m`
  const midnight = new Date(now).setHours(0, 0, 0, 0)
  if (at.getTime() >= midnight || gone < 12 * HOUR) return `${Math.floor(gone / HOUR)}h`
  if (at.getTime() >= new Date(midnight).setDate(new Date(midnight).getDate() - 1)) return 'Yesterday'
  const year = at.getFullYear() === new Date(now).getFullYear() ? undefined : 'numeric'
  return at.toLocaleDateString('en', { month: 'short', day: 'numeric', year })
}

/** How many mentions and replies in their threads the caller has not seen. */
export function useUnseen(): number {
  const { can } = useAuth()
  const unread = useQuery({ queryKey: unreadKey, queryFn: fetchUnread, enabled: can(Permission.RoomRead) })
  return unread.data?.reduce((n, u) => n + u.mentions + (u.threads ?? 0), 0) ?? 0
}

/** The number of the bell: what waits for the caller and what they have not seen. */
export function useActivityCount(): number {
  return useWaitingCount() + useUnseen()
}
