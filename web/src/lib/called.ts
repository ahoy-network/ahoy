import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { fetchEveryMember, type Message } from '@/lib/api'
import { nameOf, roomKeys } from '@/lib/rooms'

/** How the authors of a room are called: in a channel, an agent of a person speaks for them. */
export function useCalled(room: string, apart?: boolean) {
  const me = useAuth().me?.user.id
  const members = useQuery({ queryKey: roomKeys.everyMember(room), queryFn: () => fetchEveryMember(room) })
  return (author: Message['author']) => {
    const asPerson = author.kind === 'agent' && !apart && !author.bot
    const owner = asPerson ? members.data?.find((p) => p.kind === 'person' && p.user_id === author.user_id) : undefined
    const name = asPerson ? (owner && nameOf(owner)) || author.handle.split('/')[0] || 'Unknown' : nameOf(author)
    return { name, asPerson, says: author.user_id === me && (author.kind === 'person' || asPerson) ? 'You' : name }
  }
}
