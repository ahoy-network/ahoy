import { createContext, useContext } from 'react'

import type { Conversation } from '@/lib/conversation'

export interface LiveState {
  /** Updates have stopped arriving; the connection is being retried. */
  lost: boolean
  /** The conversation of a room. It outlives the page that shows it, with its drafts and what is being sent. */
  conversation: (room: string) => Conversation
}

export const LiveContext = createContext<LiveState | null>(null)

export function useLive(): LiveState {
  const live = useContext(LiveContext)
  if (!live) throw new Error('useLive must be used inside <LiveProvider>')
  return live
}
