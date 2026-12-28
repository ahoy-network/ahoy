import type { InboxHold, InboxState } from '@/lib/api'

export const inboxKeys = {
  all: ['inbox'] as const,
  list: (state: InboxState, agent: string) => ['inbox', 'list', { state, agent }] as const,
  waiting: ['inbox', 'waiting'] as const,
  drafts: ['inbox', 'drafts'] as const,
}

/** Why an item does not wake its agent. */
export const holdText: Record<InboxHold, string> = {
  agent_paused: 'Does not wake it: the agent is paused',
  room_paused: 'Does not wake it: agents are paused in the channel',
  room_inbox: 'Does not wake it: the channel only leaves messages in the inbox',
  policy: 'Does not wake it: you did not allow its author to',
}
