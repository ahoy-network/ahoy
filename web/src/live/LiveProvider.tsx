import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState, type ReactNode } from 'react'

import { useAuth } from '@/auth/context'
import { connect } from '@/live/connection'
import { LiveContext, type LiveState } from '@/live/context'
import { coalesce } from '@/lib/coalesce'
import { Conversation } from '@/lib/conversation'
import { inboxKeys } from '@/lib/inbox'
import { Permission } from '@/lib/permissions'
import { unreadKey } from '@/lib/rooms'

class Hub {
  private readonly conversations = new Map<string, Conversation>()
  private readonly client: QueryClient
  private readonly refreshRooms: () => void
  private readonly refreshUnread: () => void
  private readonly refreshInbox: () => void

  constructor(client: QueryClient) {
    this.client = client
    this.refreshRooms = coalesce(() => client.invalidateQueries({ queryKey: ['rooms'] }))
    this.refreshUnread = coalesce(() => client.invalidateQueries({ queryKey: unreadKey }))
    this.refreshInbox = coalesce(() => client.invalidateQueries({ queryKey: inboxKeys.all }))
  }

  readonly conversation = (room: string): Conversation => {
    let found = this.conversations.get(room)
    if (!found) {
      found = new Conversation(room, this.refreshUnread)
      this.conversations.set(room, found)
    }
    return found
  }

  connect(lost: (lost: boolean) => void): () => void {
    return connect({
      sync: () => {
        this.refreshRooms()
        this.refreshUnread()
        this.refreshInbox()
        for (const c of this.conversations.values()) c.hear()
      },
      rooms: () => {
        this.refreshRooms()
        this.refreshUnread()
        this.refreshInbox() // leaving a room hides what was said in it
      },
      inbox: this.refreshInbox,
      messages: (room, rev) => {
        this.refreshUnread()
        this.conversations.get(room)?.hear(rev)
      },
      lost,
      // The session may be over.
      refused: () => void this.client.invalidateQueries({ queryKey: ['me'] }),
    })
  }
}

/** Keeps rooms, unread counts and conversations up to date for its children. */
export function LiveProvider({ children }: { children: ReactNode }) {
  const client = useQueryClient()
  const allowed = useAuth().can(Permission.RoomRead)
  const [hub] = useState(() => new Hub(client))
  const [lost, setLost] = useState(false)

  useEffect(() => (allowed ? hub.connect(setLost) : undefined), [allowed, hub])

  const value = useMemo<LiveState>(() => ({ lost, conversation: hub.conversation }), [lost, hub])
  return <LiveContext.Provider value={value}>{children}</LiveContext.Provider>
}
