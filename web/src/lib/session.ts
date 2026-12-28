import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

import { teamAgentsKey } from '@/lib/agents'
import type { Exchange, Message, TeamAgent } from '@/lib/api'
import { idOf } from '@/lib/exchanges'
import { apiPath } from '@/lib/server'
import { stream } from '@/live/stream'

/** One line of what happened in an agent's own program. */
export interface SessionEntry {
  id: string
  kind: 'said' | 'answer' | 'tool' | 'woken' | 'note' | 'end'
  at: string
  text?: string
  /** The text goes on in the program. */
  cut?: boolean
  images?: number
  tool?: string
  state?: 'running' | 'done' | 'failed' | 'stopped'
  ms?: number
}

export interface Doing {
  what: '' | 'thinking' | 'writing' | 'compacting'
  /** The answer it is writing, so far. */
  text?: string
  since?: string
}

type Status = 'shown' | 'off' | 'unsupported' | 'unreadable'

interface SessionUpdate {
  view: string
  status: Status
  reset?: boolean
  title?: string
  more?: boolean
  entries?: SessionEntry[]
  doing: Doing
}

export interface Session {
  /** `silent` is a machine that did not answer. */
  status: Status | 'asking' | 'silent'
  title: string
  /** There are entries before the first one. */
  more: boolean
  entries: SessionEntry[]
  doing: Doing
}

const ASKING: Session = { status: 'asking', title: '', more: false, entries: [], doing: { what: '' } }

/** How long a machine may take to answer before saying that it did not. */
const PATIENCE = 12_000
const PAGE = 100
const MOST = 1000

/** The session after an update. An entry with the id of an earlier one replaces it. */
export function apply(before: Session, u: SessionUpdate): Session {
  let entries = u.reset ? [] : before.entries
  if (u.entries?.length) {
    const at = new Map(entries.map((e, i) => [e.id, i]))
    entries = [...entries]
    for (const e of u.entries) {
      const i = at.get(e.id)
      if (i === undefined) at.set(e.id, entries.push(e) - 1)
      else entries[i] = e
    }
  }
  return {
    status: u.status,
    title: u.title ?? '',
    more: u.reset ? !!u.more : before.more,
    entries,
    doing: u.doing,
  }
}

export interface SessionView extends Session {
  /** Absent when no more of it can be asked for. */
  loadEarlier?: () => void
  loadingEarlier: boolean
}

/** Looks at the session of one of the caller's agents for as long as it is shown. */
export function useSession(agent: string | undefined): SessionView {
  const client = useQueryClient()
  const [asked, setAsked] = useState({ agent, entries: PAGE })
  // Which question the session answers, to tell one that is still to come.
  const [got, setGot] = useState<{ agent?: string; entries: number; session: Session }>({ entries: 0, session: ASKING })
  const entries = asked.agent === agent ? asked.entries : PAGE

  useEffect(() => {
    if (!agent) return
    let session = ASKING
    const late = setTimeout(() => {
      session = { ...ASKING, status: 'silent' }
      setGot({ agent, entries, session })
    }, PATIENCE)
    const events = {
      session: (data: string) => {
        const u = JSON.parse(data) as SessionUpdate
        // Without its start, what comes says nothing.
        if (!u.reset && session.status !== 'shown') return
        clearTimeout(late)
        session = apply(session, u)
        setGot({ agent, entries, session })
      },
    }
    const close = stream(apiPath(`/api/v1/workspaces/${agent}/session?entries=${entries}`), events, {
      // Perhaps it was turned off, or is not the caller's any more.
      refused: () => void client.invalidateQueries({ queryKey: teamAgentsKey }),
    })
    return () => {
      clearTimeout(late)
      close()
    }
  }, [agent, client, entries])

  const session = got.agent === agent ? got.session : ASKING
  const loadingEarlier = session.status === 'shown' && got.entries !== entries
  return {
    ...session,
    loadingEarlier,
    loadEarlier:
      session.more && entries < MOST ? () => setAsked({ agent, entries: Math.min(entries * 3, MOST) }) : undefined,
  }
}

/** Whether there is a session of the agent to look at: one of a machine, that its owner did not turn off. */
export const canLook = (agent: TeamAgent | undefined): agent is TeamAgent =>
  !!agent?.mine && !!agent.session?.online && agent.session.via === 'machine' && agent.show_session !== false

export type SessionRow =
  | { kind: 'message'; id: string; at: string; message: Message }
  | { kind: 'exchange'; id: string; at: string; exchange: Exchange }
  | { kind: 'entry'; id: string; at: string; entry: SessionEntry }
  | { kind: 'tools'; id: string; at: string; tools: SessionEntry[] }

/**
 * What was said through Ahoy, and between agents, among what happened in the program, by time, with
 * tools used in a row together. What was said before a session whose start is
 * not loaded waits until it is.
 */
export function rowsOf(
  messages: Message[],
  session?: Pick<Session, 'entries' | 'more'>,
  exchanges: Exchange[] = [],
): SessionRow[] {
  const entries = session?.entries ?? []
  const rows: SessionRow[] = []
  const start = session?.more && entries[0] ? Date.parse(entries[0].at) : -Infinity
  const waiting = [
    ...messages.map((m): SessionRow => ({
      kind: 'message',
      id: m.id,
      at: m.created_at,
      message: m,
    })),
    ...exchanges.map((x): SessionRow => ({
      kind: 'exchange',
      id: idOf(x),
      at: x.at,
      exchange: x,
    })),
  ]
    .filter((r) => Date.parse(r.at) >= start)
    .sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
  let next = 0
  const messagesUntil = (time: number) => {
    for (let r = waiting[next]; r && Date.parse(r.at) <= time; r = waiting[++next]) rows.push(r)
  }
  for (const entry of entries) {
    messagesUntil(Date.parse(entry.at))
    const last = rows.at(-1)
    if (entry.kind !== 'tool') rows.push({ kind: 'entry', id: entry.id, at: entry.at, entry })
    else if (last?.kind === 'tools') last.tools.push(entry)
    else rows.push({ kind: 'tools', id: entry.id, at: entry.at, tools: [entry] })
  }
  messagesUntil(Infinity)
  return rows
}

/** Who a row is by, to say it once for several in a row. */
export function byOf(row: SessionRow): 'me' | 'agent' | 'none' | 'ahoy' {
  if (row.kind === 'message' || row.kind === 'exchange') return 'ahoy'
  if (row.kind === 'tools' || row.entry.kind === 'answer') return 'agent'
  return row.entry.kind === 'said' ? 'me' : 'none'
}

/** A tool as people read it: the ones of MCP come as mcp__server__tool. */
export function toolName(tool = ''): string {
  const [, server, name] = /^mcp__(.+?)__(.+)$/.exec(tool) ?? []
  return server && name ? `${server} · ${name.replaceAll('_', ' ')}` : tool
}

/** "12 s", "3 min", "1 h 5 min". */
export function lasted(ms: number): string {
  const s = Math.max(0, ms) / 1000
  if (s < 10 && s % 1 !== 0) return `${s.toFixed(1)} s`
  if (s < 60) return `${Math.floor(s)} s`
  const min = Math.floor(s / 60)
  return min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${min % 60} min`
}
