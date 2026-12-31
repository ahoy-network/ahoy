import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'

import { useAuth } from '@/auth/context'
import { fetchUnread } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { setBadge } from '@/lib/push'
import { unreadKey } from '@/lib/rooms'
import { useServers } from '@/lib/servers'
import { useWaitingCount } from '@/lib/waiting'

/** Keeps the number on the icon of the installed app: what is unread and what waits, in every server. */
export function useBadge(): void {
  const { can } = useAuth()
  const unread = useQuery({ queryKey: unreadKey, queryFn: fetchUnread, enabled: can(Permission.RoomRead) }).data
  const waiting = useWaitingCount()
  const elsewhere = useServers().servers.reduce((n, s) => n + (s.current ? 0 : s.pending), 0)
  const count = unread && unread.reduce((n, u) => n + u.messages + (u.threads ?? 0), 0) + waiting + elsewhere

  useEffect(() => {
    if (count !== undefined) setBadge(count)
  }, [count])
}
