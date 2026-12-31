import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { askForDraft, declineDraft, dropDraft, fetchEveryDraft, sendDraft, trustAgent, type Draft } from '@/lib/api'
import { inboxKeys } from '@/lib/inbox'
import { Permission } from '@/lib/permissions'
import { nameOf } from '@/lib/rooms'
import { useLive } from '@/live/context'

const oldestFirst = (drafts: Draft[]) => [...drafts].reverse()

/** Answers that the caller's agents prepare for them, or that wait for them to send, from the oldest. */
export function useDrafts() {
  const { can } = useAuth()
  // Under the keys that a notice about inboxes already refreshes.
  return useQuery({ queryKey: inboxKeys.drafts, queryFn: fetchEveryDraft, select: oldestFirst, enabled: can(Permission.RoomRead) })
}

/** Whether it is for the caller to decide: an agent has written it. */
export const isReady = (d: Draft) => d.state !== 'asked'

/** Asks an agent of the caller to prepare the answer to a message. */
export function useAsk(room: string, message: string) {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (agent: string) => askForDraft(room, message, agent),
    onSuccess: () => client.invalidateQueries({ queryKey: inboxKeys.drafts }),
  })
}

/** What the caller does with a draft. Its text outlives the page while they change it. */
export function useDraft(draft: Draft) {
  const client = useQueryClient()
  const conversation = useLive().conversation(draft.room.id)
  const place = `draft:${draft.id}`
  const settle = () => client.invalidateQueries({ queryKey: inboxKeys.drafts })
  const done = async () => {
    conversation.drafts.delete(place)
    conversation.hear()
    await settle()
  }
  return {
    text: conversation.drafts.get(place) ?? draft.body,
    keep: (text: string) => void conversation.drafts.set(place, text),
    send: useMutation({
      mutationFn: async ({ body, outside, always }: { body: string; outside?: boolean; always?: boolean }) => {
        // First: if it fails nothing was sent, and trying again repeats nothing.
        if (always) await trustAgent(draft.room.id, draft.agent.workspace_id)
        return sendDraft(draft.id, body, outside)
      },
      onSuccess: done,
      onError: settle,
    }),
    drop: useMutation({
      mutationFn: (reason?: string) => (draft.origin === 'asked' ? dropDraft(draft.id) : declineDraft(draft.id, reason || undefined)),
      onSuccess: done,
      onError: settle,
    }),
  }
}

/** Who will have what the agent sends. */
export function goesTo({ room, to, to_outside, outside }: Draft): string {
  if (to_outside && outside) return outside
  if (room.kind !== 'dm') return `#${room.slug}`
  return new Intl.ListFormat('en').format((to ?? []).map(nameOf)) || 'a direct message'
}
