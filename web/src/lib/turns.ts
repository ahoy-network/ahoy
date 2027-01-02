import { useMutation, useQuery, useQueryClient, type UseMutationResult } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

import { changeBotTurn, fetchBotTurns, type BotTurn } from '@/lib/api'
import { inboxKeys } from '@/lib/inbox'

// Under the keys of the agents, so that a notice about them asks again.
export const botTurnsKey = (bot: string) => ['workspaces', 'team', 'turns', bot] as const

const LAST = 60 // seconds from which one is told that the time ends

/** A turn, with when it ends by the clock of this browser. */
export interface TurnNow extends BotTurn {
  until: number
}

const now = (t: BotTurn): TurnNow => ({ ...t, until: Date.now() + t.ends_in * 1000 })

export const botTurnsQuery = (bot: string) => ({
  queryKey: botTurnsKey(bot),
  queryFn: async () => (await fetchBotTurns(bot)).map(now),
  // A notice says each change, and one may be lost. Nobody tells when one ends by itself, and who waits for the bot to stop does not wait for a notice.
  refetchInterval: (query: { state: { data?: TurnNow[] } }) =>
    Math.min(
      30_000,
      ...(query.state.data ?? []).map((t) => (t.state === 'stopping' ? 2_000 : t.state === 'taken' ? Math.max(1_000, t.until - Date.now() + 500) : 30_000)),
    ),
  retry: false,
})

/** Who has each environment of a bot of the caller's. */
export const useBotTurns = (bot: string, enabled = true) => useQuery({ ...botTurnsQuery(bot), enabled })

export interface TurnChange {
  do: 'take' | 'extend' | 'give'
  note?: string
}

export function useTurnChange(bot: string, place: number): UseMutationResult<BotTurn, Error, TurnChange> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (change: TurnChange) => changeBotTurn(bot, place, change),
    onSuccess: (turn) => client.setQueryData<TurnNow[]>(botTurnsKey(bot), (all) => all?.map((t) => (t.place === place ? now(turn) : t))),
    // Also after a refusal: it ended by itself meanwhile.
    onSettled: () => Promise.all([client.invalidateQueries({ queryKey: botTurnsKey(bot) }), client.invalidateQueries({ queryKey: inboxKeys.botAsks })]),
  })
}

/** How long a turn has left, each second, and whether it is about to end. */
export function useTimeLeft(until: number): { text: string; last: boolean } {
  const [at, setAt] = useState(() => Date.now())
  useEffect(() => {
    const tick = setInterval(() => setAt(Date.now()), 1000)
    return () => clearInterval(tick)
  }, [])
  const left = Math.max(0, Math.ceil((until - at) / 1000))
  return { text: `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`, last: left <= LAST }
}
