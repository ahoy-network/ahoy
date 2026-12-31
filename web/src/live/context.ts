import { createContext, useContext } from 'react'

import type { ContextDraft } from '@/lib/context'
import type { Conversation } from '@/lib/conversation'
import type { SeenSession } from '@/lib/session'

export interface LiveState {
  /** Updates have stopped arriving; the connection is being retried. */
  lost: boolean
  /** The conversation of a room. It outlives the page that shows it, with its drafts and what is being sent. */
  conversation: (room: string) => Conversation
  /** All the threads and mentions were read. */
  sawActivity: () => void
  /** What the caller is writing in contexts; it outlives the page too. */
  contextDrafts: Map<string, ContextDraft>
  /** The session of each agent as it was last seen. Only here: a session is never kept on the device. */
  sessions: Map<string, SeenSession>
}

export const LiveContext = createContext<LiveState | null>(null)

export function useLive(): LiveState {
  const live = useContext(LiveContext)
  if (!live) throw new Error('useLive must be used inside <LiveProvider>')
  return live
}
