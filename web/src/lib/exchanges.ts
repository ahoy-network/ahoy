import { useInfiniteQuery } from '@tanstack/react-query'
import { useEffect } from 'react'

import {
  fetchExchanges,
  type Exchange,
  type ExchangeParty,
  type ExchangesWith,
  type Person,
  type Room,
  type RoomMember,
} from '@/lib/api'
import { firstName } from '@/lib/agents'
import { nameOf } from '@/lib/rooms'

export const exchangesKey = ['exchanges'] as const

/** What names an exchange in the address of the page. */
export const idOf = (x: Pick<Exchange, 'room_id' | 'message_id'>) => [x.room_id, x.message_id].filter(Boolean).join('.')

/**
 * What agents said to each other in a conversation, back to a moment: the
 * oldest message shown, or nothing for all of it.
 */
export function useExchanges(of: ExchangesWith | undefined, since: string | undefined) {
  const query = useInfiniteQuery({
    queryKey: [...exchangesKey, of],
    queryFn: ({ pageParam }) => fetchExchanges(of!, pageParam),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => (last.page.more ? pages.reduce((n, p) => n + p.items.length, 0) : undefined),
    enabled: !!of,
  })
  const items = query.data?.pages.flatMap((p) => p.items) ?? []
  const oldest = items.at(-1)
  const wanting = query.hasNextPage && !query.isFetching && !query.isError && (!since || !oldest || oldest.at >= since)
  const { fetchNextPage } = query
  useEffect(() => {
    if (wanting) void fetchNextPage()
  }, [wanting, fetchNextPage])
  return {
    items: since ? items.filter((x) => Date.parse(x.at) >= Date.parse(since)) : items,
    error: query.error,
    retry: () => void query.refetch(),
  }
}

/** How an agent is called to the caller: "your Desk", "Bob’s Server", or a person or a bot by name. */
export function called(p: ExchangeParty, me: string, people: Person[] | undefined): string {
  if (!p.workspace_id) return p.user_id === me ? 'you' : nameOf(p)
  if (p.handle && !p.handle.includes('/')) return nameOf(p) // a bot, which is of the server
  if (p.user_id === me) return `your ${nameOf(p)}`
  const owner = people?.find((x) => x.id === p.user_id)
  return `${firstName(owner?.name || p.handle.split('/')[0] || 'Someone')}’s ${nameOf(p)}`
}

export const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

const betweenAgents = (dm: Room) => dm.between === 'agents'

export interface Direct {
  /** Whom it is with, when it is what agents said and the two people have not written yet. */
  person?: RoomMember
  dm?: Room
  /** The conversations of agents it shows. */
  agents: Room[]
}

/**
 * The direct messages to list: what two agents say to each other goes in the
 * one of their owners or, when both have the same, in the chat with each.
 */
export function arrange(dms: Room[]): {
  direct: Direct[]
  ofAgent: Map<string, Room[]>
} {
  const direct: Direct[] = dms.filter((dm) => !betweenAgents(dm)).map((dm) => ({ dm, agents: [] }))
  const ofAgent = new Map<string, Room[]>()
  for (const talk of dms.filter(betweenAgents)) {
    const person = talk.with?.find((m) => m.kind === 'person')
    if (!person) {
      for (const { workspace_id: id } of talk.with ?? []) if (id) ofAgent.set(id, [...(ofAgent.get(id) ?? []), talk])
      continue
    }
    let found = direct.find((d) =>
      d.dm
        ? d.dm.with?.length === 1 && d.dm.with[0]!.kind === 'person' && d.dm.with[0]!.user_id === person.user_id
        : d.person?.user_id === person.user_id,
    )
    if (!found) direct.push((found = { person, agents: [] }))
    found.agents.push(talk)
  }
  return { direct, ofAgent }
}
