import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState, type ReactNode } from 'react'

import { useAuth } from '@/auth/context'
import { accountKey } from '@/lib/api'
import { connect } from '@/live/connection'
import { LiveContext, type LiveState } from '@/live/context'
import { everyoneKey, teamAgentsKey } from '@/lib/agents'
import { agentSessionsKey } from '@/lib/agentSessions'
import { coalesce } from '@/lib/coalesce'
import { contextKeys, type ContextDraft } from '@/lib/context'
import { Conversation } from '@/lib/conversation'
import { exchangesKey } from '@/lib/exchanges'
import { inboxKeys } from '@/lib/inbox'
import { doorKey, serverInvitationsKey } from '@/lib/invitations'
import { Permission } from '@/lib/permissions'
import { picturesKey } from '@/lib/pictures'
import { clearNotices } from '@/lib/push'
import { activityKey, latestKey, unreadKey } from '@/lib/rooms'
import { shelf } from '@/lib/seen'
import { membersKey } from '@/lib/servers'
import type { SeenSession } from '@/lib/session'
import { everyBotToolsKey } from '@/lib/tools'

class Hub {
  readonly contextDrafts = new Map<string, ContextDraft>()
  readonly sessions = new Map<string, SeenSession>()
  private readonly conversations = new Map<string, Conversation>()
  private readonly client: QueryClient
  private readonly refreshRooms: () => void
  private readonly refreshUnread: () => void
  private readonly refreshLatest: () => void
  private readonly refreshForMe: () => void
  private readonly refreshInbox: () => void
  private readonly refreshContext: () => void
  private readonly refreshAgents: () => void
  private readonly refreshActivity: () => void
  private readonly refreshPeople: () => void
  private readonly refreshExchanges: () => void
  private readonly refreshTeam: () => void

  constructor(client: QueryClient) {
    this.client = client
    this.refreshRooms = coalesce(() => client.invalidateQueries({ queryKey: ['rooms'] }))
    this.refreshUnread = coalesce(() => client.invalidateQueries({ queryKey: unreadKey }))
    this.refreshLatest = coalesce(() => client.invalidateQueries({ queryKey: latestKey }))
    this.refreshForMe = coalesce(() => client.invalidateQueries({ queryKey: activityKey }))
    this.refreshInbox = coalesce(() => client.invalidateQueries({ queryKey: inboxKeys.all }))
    this.refreshContext = coalesce(() => client.invalidateQueries({ queryKey: contextKeys.all }))
    this.refreshAgents = coalesce(() =>
      Promise.all([
        client.invalidateQueries({ queryKey: agentSessionsKey }),
        client.invalidateQueries({ queryKey: teamAgentsKey }),
        client.invalidateQueries({ queryKey: everyBotToolsKey }),
      ]),
    )
    this.refreshActivity = coalesce(() => client.invalidateQueries({ queryKey: teamAgentsKey }))
    this.refreshExchanges = coalesce(() => client.invalidateQueries({ queryKey: exchangesKey }))
    // Also what the caller may do, which may have changed, or whether they are still in it.
    this.refreshTeam = coalesce(() =>
      Promise.all([
        client.invalidateQueries({ queryKey: ['me'] }),
        client.invalidateQueries({ queryKey: accountKey }),
        client.invalidateQueries({ queryKey: membersKey }),
        client.invalidateQueries({ queryKey: doorKey }),
        client.invalidateQueries({ queryKey: serverInvitationsKey }),
      ]),
    )
    this.refreshPeople = coalesce(() =>
      Promise.all([client.invalidateQueries({ queryKey: ['people'] }), client.invalidateQueries({ queryKey: picturesKey })]),
    )
  }

  readonly conversation = (room: string): Conversation => {
    let found = this.conversations.get(room)
    if (!found) {
      found = new Conversation(
        room,
        (thread) => {
          this.refreshUnread()
          this.refreshForMe()
          this.refreshExchanges()
          clearNotices(room, thread).catch(() => {})
        },
        shelf(room),
      )
      this.conversations.set(room, found)
    }
    return found
  }

  readonly sawActivity = () => {
    this.refreshUnread()
    this.refreshForMe()
    for (const c of this.conversations.values()) c.sawThreads()
  }

  connect(lost: (lost: boolean) => void): () => void {
    return connect({
      sync: () => {
        this.refreshRooms()
        this.refreshUnread()
        this.refreshLatest()
        this.refreshForMe()
        this.refreshInbox()
        this.refreshContext()
        this.refreshAgents()
        this.refreshPeople()
        this.refreshExchanges()
        void this.client.invalidateQueries({ queryKey: serverInvitationsKey })
        for (const c of this.conversations.values()) c.hear()
      },
      rooms: () => {
        this.refreshRooms()
        this.refreshUnread()
        this.refreshLatest()
        this.refreshForMe()
        this.refreshInbox() // leaving a room hides what was said in it
        this.refreshContext() // as a new role changes who may write
      },
      inbox: this.refreshInbox,
      context: this.refreshContext,
      agents: this.refreshAgents,
      activity: this.refreshActivity,
      people: () => {
        this.refreshPeople()
        this.refreshRooms() // a direct message is called like its people
      },
      presence: () => void this.client.invalidateQueries({ queryKey: everyoneKey }),
      team: () => {
        this.refreshTeam()
        this.refreshPeople()
        this.refreshAgents()
        this.refreshRooms()
      },
      messages: (room, rev) => {
        this.refreshUnread()
        this.refreshLatest()
        this.refreshForMe()
        this.refreshExchanges()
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

  const value = useMemo<LiveState>(() => ({ lost, conversation: hub.conversation, sawActivity: hub.sawActivity, contextDrafts: hub.contextDrafts, sessions: hub.sessions }), [lost, hub])
  return <LiveContext.Provider value={value}>{children}</LiveContext.Provider>
}
