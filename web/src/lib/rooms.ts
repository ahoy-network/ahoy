import type { Room, RoomMember, RoomRole } from '@/lib/api'

export const roomKeys = {
  lists: ['rooms', 'list'] as const,
  list: (joined: boolean) => ['rooms', 'list', { joined }] as const,
  joined: ['rooms', 'list', 'joined'] as const,
  dms: ['rooms', 'list', 'dms'] as const,
  detail: (id: string) => ['rooms', 'detail', id] as const,
  members: (id: string) => ['rooms', 'detail', id, 'members'] as const,
  everyMember: (id: string) => ['rooms', 'detail', id, 'members', 'all'] as const,
  panels: (id: string) => ['rooms', 'detail', id, 'panels'] as const,
  invitations: (id: string) => ['rooms', 'detail', id, 'invitations'] as const,
  ownerless: ['rooms', 'ownerless'] as const,
  /** Who creates them, for who administers the server. */
  creation: ['rooms', 'creation'] as const,
  mayCreate: ['rooms', 'creation', 'mine'] as const,
  trusting: (agent: string) => ['rooms', 'trusting', agent] as const,
}

export const unreadKey = ['unread'] as const
export const latestKey = ['latest'] as const
export const activityKey = ['activity'] as const

export const nameOf = (who?: { name: string; handle: string; deleted?: boolean }) =>
  (who?.name || who?.handle || 'Unknown') + (who?.deleted ? ' · deleted' : '')

/** A bot is of the server, so its handle is its own: helper, where the agent of a person is ann/laptop. */
export const isBot = (who: Pick<RoomMember, 'workspace_id' | 'handle'>) =>
  !!who.workspace_id && !!who.handle && !who.handle.includes('/')

/** Who the caller has in a direct message, without who is only there for an agent of theirs. */
export function othersIn(dm: Room): RoomMember[] {
  const all = dm.with ?? []
  return all.filter((m) => m.kind === 'agent' || !ownsAgentIn(all, m))
}

/** Someone else who reads a direct message because an agent of theirs is in it, and that agent. */
export function ownerIn(dm: Room): { owner: RoomMember; agent: RoomMember } | undefined {
  for (const owner of dm.with ?? []) {
    const agent = owner.kind === 'person' && dm.with?.find((m) => m.kind === 'agent' && m.user_id === owner.user_id)
    if (agent) return { owner, agent }
  }
}

const ownsAgentIn = (all: RoomMember[], person: RoomMember) =>
  all.some((m) => m.kind === 'agent' && m.user_id === person.user_id)

export const titleOf = (room: Room) =>
  room.kind === 'dm' ? othersIn(room).map(nameOf).join(', ') || nameOf() : room.name

export const handlesOf = (dm: Room) =>
  othersIn(dm)
    .filter((m) => m.handle)
    .map((m) => `@${m.handle}`)
    .join(', ')

export const hasAgent = (dm: Room) => othersIn(dm).some((m) => m.kind === 'agent')

export const pathOf = (room: Room) => `/${room.kind === 'dm' ? 'dms' : 'rooms'}/${room.id}`

/** Of a direct message between the caller and one agent alone, whoever owns it: that agent. */
export function onlyIn(dm: Room): RoomMember | undefined {
  const others = othersIn(dm)
  const [only] = others
  return others.length === 1 && only?.kind === 'agent' ? only : undefined
}

/** The same, when the agent is theirs. */
export function ownAgentIn(dm: Room, me: string): RoomMember | undefined {
  const only = onlyIn(dm)
  return only?.user_id === me ? only : undefined
}

/** The person who owns an agent in a direct message, as the conversation knows them. */
export const ownerOf = (dm: Room, agent: RoomMember) =>
  dm.with?.find((m) => m.kind === 'person' && m.user_id === agent.user_id)

/** "2 people · 1 agent" */
export function headcount(room: Pick<Room, 'people' | 'agents' | 'guests'>): string {
  const guests = room.guests ? ` (${room.guests} ${room.guests === 1 ? 'guest' : 'guests'})` : ''
  const people = `${room.people} ${room.people === 1 ? 'person' : 'people'}${guests}`
  return `${people} · ${room.agents} ${room.agents === 1 ? 'agent' : 'agents'}`
}

/** What each role may do in a channel, to choose one. Agents are never admins. */
export const ROOM_ROLES: { value: RoomRole; label: string; hint: string }[] = [
  { value: 'admin', label: 'Admin', hint: 'Changes the settings, the members and their roles' },
  { value: 'member', label: 'Member', hint: 'Reads and writes, and brings their agents' },
  { value: 'observer', label: 'Observer', hint: 'Only reads' },
]
/** They stay in sight of whoever gives a role, with the reason. */
export const GUEST_ROLES = ROOM_ROLES.map((r) =>
  r.value === 'admin' ? { ...r, hint: 'Guests of the server cannot be admins', disabled: true } : r,
)
export const AGENT_ROLES = [
  { value: 'member' as RoomRole, label: 'Member', hint: 'Reads and writes' },
  { value: 'observer' as RoomRole, label: 'Observer', hint: 'Only reads' },
]
export const roleName = (role: RoomRole) => ROOM_ROLES.find((r) => r.value === role)?.label ?? 'Owner'
