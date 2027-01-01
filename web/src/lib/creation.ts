import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { fetchMayCreateRooms } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { roomKeys } from '@/lib/rooms'

/** Whether the caller creates channels, which the server decides. A guest never does, so nothing is asked for them. */
export function useMayCreateRooms(): boolean {
  const { can } = useAuth()
  const member = can(Permission.TeamRead) && can(Permission.RoomWrite)
  const may = useQuery({ queryKey: roomKeys.mayCreate, queryFn: fetchMayCreateRooms, enabled: member })
  return member && !!may.data
}
