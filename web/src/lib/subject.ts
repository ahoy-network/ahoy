import { useAuth } from '@/auth/context'
import type { Person, Room, RoomMember, TeamAgent } from '@/lib/api'
import { firstName, useEveryone, useTeamAgents } from '@/lib/agents'
import { nameOf, othersIn, ownerOf } from '@/lib/rooms'

/** Who a conversation is with, as its header and its first lines tell it. */
export type Subject =
  | { kind: 'room' }
  | { kind: 'person'; member: RoomMember; person?: Person }
  | {
      kind: 'agent'
      member: RoomMember
      /** Absent when the directory does not list it, as with an agent met only in a room. */
      agent?: TeamAgent
      mine: boolean
      /** "you", or the owner's first name. */
      owner: string
    }
  | { kind: 'group'; members: RoomMember[] }

export function useSubject(room: Room): Subject {
  const me = useAuth().me?.user.id ?? ''
  const dm = room.kind === 'dm'
  const agents = useTeamAgents(dm)
  const people = useEveryone(dm)
  if (!dm) return { kind: 'room' }

  const others = othersIn(room)
  const [only] = others
  if (others.length !== 1 || !only) return { kind: 'group', members: others }
  if (only.kind === 'person') return { kind: 'person', member: only, person: people.data?.find((p) => p.id === only.user_id) }

  const mine = only.user_id === me
  const owner = ownerOf(room, only) ?? people.data?.find((p) => p.id === only.user_id)
  return {
    kind: 'agent',
    member: only,
    agent: agents.data?.find((a) => a.id === only.workspace_id),
    mine,
    owner: mine ? 'you' : firstName(nameOf(owner)),
  }
}
