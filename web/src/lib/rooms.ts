import type { Room, RoomMember } from '@/lib/api'

export const roomKeys = {
  lists: ['rooms', 'list'] as const,
  list: (joined: boolean) => ['rooms', 'list', { joined }] as const,
  joined: ['rooms', 'list', 'joined'] as const,
  dms: ['rooms', 'list', 'dms'] as const,
  detail: (id: string) => ['rooms', 'detail', id] as const,
  members: (id: string) => ['rooms', 'detail', id, 'members'] as const,
  everyMember: (id: string) => ['rooms', 'detail', id, 'members', 'all'] as const,
  invitations: (id: string) => ['rooms', 'detail', id, 'invitations'] as const,
  ownerless: ['rooms', 'ownerless'] as const,
}

export const unreadKey = ['unread'] as const

export const nameOf = (who?: { name: string; handle: string }) => who?.name || who?.handle || 'Unknown'

/** The other side of a direct message: the agent, when there is one. */
export function otherSide(dm: Room): RoomMember | undefined {
  return dm.with?.find((m) => m.kind === 'agent') ?? dm.with?.[0]
}

export const titleOf = (room: Room) => (room.kind === 'dm' ? nameOf(otherSide(room)) : room.name)

export const pathOf = (room: Room) => `/${room.kind === 'dm' ? 'dms' : 'rooms'}/${room.id}`
