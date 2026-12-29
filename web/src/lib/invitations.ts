import { useQuery, useQueryClient } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import {
  fetchDoor,
  fetchJoinedRooms,
  fetchOtherRooms,
  fetchReceived,
  fetchServerInvitations,
  type IssuedServerInvitation,
  type Room,
} from '@/lib/api'
import { inviteUrl } from '@/lib/invite'
import { Permission } from '@/lib/permissions'
import { roomKeys } from '@/lib/rooms'

export const doorKey = ['server', 'door'] as const
export const serverInvitationsKey = ['server', 'invitations'] as const
export const receivedKey = ['account', 'invitations'] as const

export function useDoor() {
  return useQuery({ queryKey: doorKey, queryFn: fetchDoor, enabled: useAuth().can(Permission.RoomRead) })
}

/** Whether the caller may invite, and whether an administrator has to approve it. */
export function useInviting(): { may: boolean; asks: boolean; paused: boolean } {
  const { can } = useAuth()
  const door = useDoor().data
  const boss = can(Permission.AdminAccess)
  return {
    may: !!door && can(Permission.RoomWrite) && (boss || door.policy !== 'admins'),
    asks: !boss && door?.policy === 'approval',
    paused: !!door?.paused,
  }
}

export function useServerInvitations(enabled = true) {
  return useQuery({
    queryKey: serverInvitationsKey,
    queryFn: fetchServerInvitations,
    enabled: useAuth().can(Permission.RoomRead) && enabled,
  })
}

/** What members proposed and waits for the caller, who administers the server. */
export function useProposed() {
  const boss = useAuth().can(Permission.AdminAccess)
  const all = useServerInvitations(boss)
  // Someone else has their own proposals in the same place.
  const data = boss ? (all.data?.filter((i) => i.state === 'proposed') ?? []) : []
  return { data, error: boss ? all.error : null, settled: !boss || !all.isPending }
}

/** What other servers sent to the caller. */
export function useReceived() {
  return useQuery({ queryKey: receivedKey, queryFn: fetchReceived, staleTime: 60_000, refetchOnWindowFocus: true })
}

/** Every channel the caller can see, by name. */
export function useVisibleRooms(enabled = true) {
  const queryKey = [...roomKeys.lists, 'visible']
  return useQuery({
    queryKey,
    queryFn: async (): Promise<Room[]> => {
      const [mine, others] = await Promise.all([fetchJoinedRooms(), fetchOtherRooms()])
      return [...mine, ...others].filter((r) => r.kind === 'room').sort((a, b) => a.slug.localeCompare(b.slug))
    },
    enabled,
  })
}

export function useRefreshInvitations() {
  const client = useQueryClient()
  return () => client.invalidateQueries({ queryKey: serverInvitationsKey })
}

/** Where an invitation just made is opened. Without a token, an earlier one still works. */
export const linkOf = ({ kind, token }: IssuedServerInvitation) =>
  token && inviteUrl({ kind: kind === 'link' ? 'join' : 'server', token })

/** What became of the email of an invitation. */
export function deliveryText({ delivery, token }: IssuedServerInvitation): string {
  if (delivery === 'sent') return 'The email is on its way. You can also share this link with them.'
  if (delivery === 'failed') return 'The email could not be sent. Share this link with them.'
  return token
    ? 'No email is sent from here. Share this link with them.'
    : 'They already had an invitation, and it still works.'
}

/** The addresses in a text, as people paste them. */
export const addressesIn = (text: string): string[] => [
  ...new Set(
    text
      .split(/[\s,;]+/)
      .map((a) => a.toLowerCase())
      .filter(Boolean),
  ),
]

/** Whether a text can be the address of someone; the server has the last word. */
export const isAddress = (text: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text)

/** How long a link may work. */
export const LINK_DAYS = [1, 7, 30].map((d) => ({ value: d, label: d === 1 ? '1 day' : `${d} days` }))
