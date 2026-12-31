import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import {
  deleteWorkspace,
  fetchEveryone,
  fetchTeamAgents,
  type AgentState,
  type Person,
  type TeamAgent,
} from '@/lib/api'

// Under the keys that changes to workspaces and people already refresh.
export const teamAgentsKey = ['workspaces', 'team'] as const
export const everyoneKey = ['people', 'list', 'all'] as const

/**
 * The caller's agents and the ones the team may see, with their presence. A
 * session that goes silent sends no notice, so it also asks from time to time.
 */
export function useTeamAgents(enabled = true) {
  return useQuery({ queryKey: teamAgentsKey, queryFn: fetchTeamAgents, refetchInterval: 30_000, enabled })
}

/**
 * Deletes one of the caller's agents. Its direct message with the caller goes
 * with it, so the conversations are asked for again too.
 */
export function useDeleteAgent(id: string, onDeleted?: () => unknown) {
  const client = useQueryClient()
  return useMutation({
    mutationFn: () => deleteWorkspace(id),
    onSuccess: async () => {
      await onDeleted?.()
      client.removeQueries({ queryKey: ['workspaces', 'detail', id] })
      client.removeQueries({ queryKey: ['agent-dm', id] })
      void client.invalidateQueries({ queryKey: ['workspaces'] })
      void client.invalidateQueries({ queryKey: ['rooms'] })
    },
  })
}

/** Everyone in the team who has signed in. Arriving is told, but leaving is not, so it also asks from time to time. */
export function useEveryone(enabled = true) {
  return useQuery({ queryKey: everyoneKey, queryFn: fetchEveryone, refetchInterval: 30_000, enabled })
}

export type Presence = 'online' | 'working' | 'waiting' | 'key' | 'paused' | 'offline'

/** The one word that decides how an agent's avatar and status look. */
export function presenceOf(agent: TeamAgent): Presence {
  if (agent.paused) return 'paused'
  if (!agent.session?.online) return 'offline'
  const { state, via } = agent.session
  if (state === 'working' || state === 'waiting') return state
  return via === 'machine' ? 'online' : 'key'
}

/** What the mark on a face means, for who does not see it. */
export const PRESENCE: Record<Presence, string> = {
  online: 'online',
  working: 'working',
  waiting: 'waiting for its owner',
  key: 'online',
  paused: 'paused',
  offline: 'offline',
}

// In the language of the sentences around it.
const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })
const STEPS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['minute', 60],
  ['hour', 60],
  ['day', 24],
  ['week', 7],
  ['month', 4.35],
  ['year', 12],
]

/** "3 hours ago", from a moment in the past. */
export function ago(iso: string, now = Date.now()): string {
  let amount = (now - new Date(iso).getTime()) / 1000
  if (amount < 60) return relative.format(0, 'second')
  amount /= 60
  for (let i = 0; i < STEPS.length; i++) {
    const [unit] = STEPS[i]!
    const next = STEPS[i + 1]
    if (!next || amount < next[1]) return relative.format(-Math.floor(amount), unit)
    amount /= next[1]
  }
  return relative.format(-Math.floor(amount), 'year')
}

/** Who an agent belongs to, as its status says it: "you" or the owner's first name. */
export function ownerName(agent: Pick<TeamAgent, 'mine' | 'owner_id'>, people: Person[] | undefined): string {
  if (agent.mine) return 'you'
  const owner = people?.find((p) => p.id === agent.owner_id)
  return firstName(owner?.name || owner?.handle || 'its owner')
}

export const firstName = (name: string) => name.split(' ')[0] ?? name

function doing(state: AgentState, mine: boolean, owner: string): string {
  switch (state) {
    case 'working':
      return 'Working'
    case 'waiting':
      return mine ? 'Needs you' : `Waiting for ${owner}`
    case 'idle':
      return 'Free'
    default:
      return 'Online'
  }
}

export interface Status {
  text: string
  tone?: 'online' | 'attention'
}

/** The line under an agent's name: whether it is there, and what decides what reaches it. */
export function agentStatus(agent: TeamAgent, owner: string, now = Date.now()): Status {
  const s = agent.session
  const seen = s?.last_seen_at ?? agent.last_seen_at
  let status: Status
  if (agent.paused) status = { text: `Paused by ${owner}`, tone: 'attention' }
  else if (s?.online && s.via !== 'machine' && !agent.bot) {
    status = { text: `${s.via === 'app' ? 'In an app' : 'With a key'} · ${ago(s.last_seen_at, now)}` }
  }
  else if (s?.online) {
    status = {
      text: [doing(s.state, agent.mine, owner), s.tool].filter(Boolean).join(' · '),
      tone: s.state === 'waiting' ? 'attention' : 'online',
    }
  }
  else if (seen) status = { text: `Offline · ${ago(seen, now)}` }
  else status = { text: 'Never connected' }
  if (agent.needs_approval) status.text += agent.mine ? ' · asks for your permission' : ` · ${owner} decides what reaches it`
  return status
}

export interface Hint {
  text: string
  tone: 'paused' | 'faint' | 'attention' | 'online'
}

/** What will become of a message written to an agent, said before it is sent. */
export function hintFor(agent: TeamAgent, owner: string, now = Date.now()): Hint | null {
  const s = agent.session
  if (agent.paused) {
    return {
      tone: 'paused',
      text: `Paused: it gets this, but won’t answer until ${agent.mine ? 'you resume it' : `${owner} resumes it`}.`,
    }
  }
  if (!s?.online) {
    if (agent.bot) return { tone: 'faint', text: 'Offline. It will get this when it is back.' }
    return {
      tone: 'faint',
      text: agent.mine
        ? 'Offline. It will get this when you connect it.'
        : `Offline. It will get this when ${owner} connects it.`,
    }
  }
  if (agent.needs_approval && !agent.mine) return { tone: 'attention', text: `${owner} decides whether this reaches it.` }
  if (agent.bot) return { tone: 'online', text: 'It answers by itself.' }
  if (s.via === 'app') {
    return { tone: 'online', text: `It will read this when ${agent.mine ? 'you ask' : `${owner} asks`} it to check its inbox.` }
  }
  if (s.via === 'key') {
    return { tone: 'online', text: `It will read this the next time it checks its inbox (last time ${ago(s.last_seen_at, now)}).` }
  }
  return null
}
