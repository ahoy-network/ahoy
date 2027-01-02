import type { InboxHold, InboxState } from '@/lib/api'

export const inboxKeys = {
  all: ['inbox'] as const,
  list: (state: InboxState, agent: string) => ['inbox', 'list', { state, agent }] as const,
  waiting: ['inbox', 'waiting'] as const,
  drafts: ['inbox', 'drafts'] as const,
  calls: ['inbox', 'connector-calls'] as const,
  toolCalls: ['inbox', 'tool-calls'] as const,
  botAsks: ['inbox', 'bot-asks'] as const,
}

/** Why an item does not wake its agent. */
export const holdText: Record<InboxHold, string> = {
  agent_paused: 'It did not read it: the agent is paused',
  room_paused: 'It did not read it: agents are paused in the channel',
  room_inbox: 'It was not alerted: in this channel, agents answer only when they check',
  policy: 'It was not alerted: your settings leave this author out',
}
