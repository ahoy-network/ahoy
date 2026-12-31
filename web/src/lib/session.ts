import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

import { teamAgentsKey } from '@/lib/agents'
import type { Exchange, Message, TeamAgent } from '@/lib/api'
import { idOf } from '@/lib/exchanges'
import { apiPath } from '@/lib/server'
import { useLive } from '@/live/context'
import { stream } from '@/live/stream'

/** One line of what happened in an agent's own program. */
export interface SessionEntry {
  id: string
  /** Only a bot has a `thought`, and a `reply`: what it said in Ahoy. */
  kind: 'said' | 'answer' | 'tool' | 'woken' | 'note' | 'end' | 'thought' | 'reply'
  at: string
  text?: string
  /** The text goes on in the program. */
  cut?: boolean
  images?: number
  tool?: string
  state?: 'running' | 'done' | 'failed' | 'stopped'
  ms?: number
  /** The message of Ahoy that a `said` is, when the owner wrote it there. */
  message?: string
  /** Of a bot: its conversation, who said it, and what a tool was given and returned. */
  talk?: string
  by?: string
  input?: string
  output?: string
  /** The environment of the bot it comes from. */
  place?: number
}

/** One of the conversations a bot takes part in at the same time. */
export interface Talk {
  id: string
  title: string
  /** Absent for a draft. */
  room?: string
  thread?: string
  state?: 'queued' | 'working'
  /** When it got to that state. */
  since: string
  place?: number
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
  talks?: Talk[]
  place?: number
}

export interface Session {
  view?: string
  /** `silent` is a machine that did not answer. */
  status: Status | 'asking' | 'silent'
  title: string
  /** There are entries before the first one. */
  more: boolean
  entries: SessionEntry[]
  doing: Doing
  talks?: Talk[]
}

const ASKING: Session = { status: 'asking', title: '', more: false, entries: [], doing: { what: '' } }

/** How long a machine may take to answer before saying that it did not. */
const PATIENCE = 12_000
const PAGE = 100
const MOST = 1000

/** `had` with what is new, where one with the id of an earlier one replaces it. */
function merge<T extends { id: string }>(had: T[], news: T[] = []): T[] {
  if (!news.length) return had
  const at = new Map(had.map((x, i) => [x.id, i]))
  const all = [...had]
  for (const x of news) {
    const i = at.get(x.id)
    if (i === undefined) at.set(x.id, all.push(x) - 1)
    else all[i] = x
  }
  return all
}

/** The session after an update. Each environment of a bot counts its entries, and starts again, by itself. */
export function apply(before: Session, u: SessionUpdate): Session {
  const { place } = u
  const kept = <T extends { place?: number }>(had: T[] = []) =>
    !u.reset ? had : before.view === u.view ? had.filter((x) => x.place !== place) : []
  const others = !!u.reset && before.view === u.view && before.entries.some((e) => e.place !== place)
  return {
    view: u.view,
    status: u.status,
    title: u.title ?? '',
    more: u.reset ? !!u.more || (others && before.more) : before.more,
    entries: merge(kept(before.entries), place ? u.entries?.map((e) => ({ ...e, id: `${place}/${e.id}`, place })) : u.entries),
    doing: u.doing,
    talks: merge(kept(before.talks), place ? u.talks?.map((t) => ({ ...t, place })) : u.talks),
  }
}

export interface SessionView extends Session {
  /** Absent when no more of it can be asked for. */
  loadEarlier?: () => void
  loadingEarlier: boolean
}

/** What is shown of a session while its machine is asked again. */
export interface SeenSession {
  /** How many entries it was asked for. */
  entries: number
  /** Absent when there was none to see. */
  session?: Session
}

/** Looks at the session of one of the caller's agents for as long as it is shown. */
export function useSession(agent: string | undefined): SessionView {
  const client = useQueryClient()
  const { sessions } = useLive()
  const seen = agent ? sessions.get(agent) : undefined
  const [asked, setAsked] = useState<{ agent?: string; entries: number }>()
  // Which question the session answers, to tell one that is still to come.
  const [got, setGot] = useState<{ agent?: string; entries: number; session: Session }>({ entries: 0, session: ASKING })
  const entries = asked && asked.agent === agent ? asked.entries : (seen?.entries ?? PAGE)

  useEffect(() => {
    if (!agent) return
    let session = ASKING
    const show = (now: Session) => {
      session = now
      // What it was doing will not be so when it is seen again.
      sessions.set(agent, { entries, session: now.status === 'shown' ? { ...now, doing: { what: '' } } : undefined })
      setGot({ agent, entries, session })
    }
    const late = setTimeout(() => show({ ...ASKING, status: 'silent' }), PATIENCE)
    const events = {
      session: (data: string) => {
        const u = JSON.parse(data) as SessionUpdate
        // Without its start, what comes says nothing.
        if (!u.reset && session.status !== 'shown') return
        clearTimeout(late)
        show(apply(session, u))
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
  }, [agent, client, entries, sessions])

  const answered = got.agent === agent
  const session = answered ? got.session : (seen?.session ?? ASKING)
  const loadingEarlier = answered && session.status === 'shown' && got.entries !== entries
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
  /** `within` is an answer of the session, which Ahoy keeps. */
  | { kind: 'message'; id: string; at: string; message: Message; within?: boolean }
  | { kind: 'exchange'; id: string; at: string; exchange: Exchange }
  | { kind: 'entry'; id: string; at: string; entry: SessionEntry }
  | { kind: 'tools'; id: string; at: string; tools: SessionEntry[] }

/** The key of the message that keeps how the agent answered to another in its session. */
const answerKey = (to: string) => `answer-${to}`

/** Whether the session of the agent has the message, or answered it: then nothing else has to say what became of it. */
export const inSession = (id: string, messages: Message[], entries: SessionEntry[] = []) =>
  messages.some((m) => m.client_key === answerKey(id)) || entries.some((e) => e.message === id)

/**
 * The entries of a session that are messages of Ahoy too: what the owner wrote
 * there, and how the agent answered, whose message has a key of its own.
 */
function alsoIn(messages: Message[], entries: SessionEntry[]) {
  const ids = new Set(messages.map((m) => m.id))
  const keys = new Map(messages.flatMap((m) => (m.client_key?.startsWith(answerKey('')) ? [[m.client_key, m] as const] : [])))
  const asked = new Set<string>()
  const answers = new Map<string, Message>()
  let answer: Message | undefined
  let last: string | undefined
  for (const e of entries) {
    if (e.kind === 'said' && e.message) {
      if (ids.has(e.message)) asked.add(e.id)
      answer = keys.get(answerKey(e.message))
      last = undefined
    } else if (e.kind === 'answer') last = e.id
    else if (e.kind === 'tool') last = undefined
    else if (e.kind === 'end') {
      if (answer && last) answers.set(last, answer)
      answer = undefined
    }
  }
  return { asked, answers }
}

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
  const { asked, answers } = alsoIn(messages, entries)
  const answersOf = new Set([...answers.values()].map((m) => m.id))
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
    .filter((r) => Date.parse(r.at) >= start && !answersOf.has(r.id))
    .sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
  let next = 0
  const messagesUntil = (time: number) => {
    for (let r = waiting[next]; r && Date.parse(r.at) <= time; r = waiting[++next]) rows.push(r)
  }
  for (const entry of entries) {
    messagesUntil(Date.parse(entry.at))
    if (asked.has(entry.id)) continue
    const answer = answers.get(entry.id)
    if (answer) {
      rows.push({ kind: 'message', id: answer.id, at: entry.at, message: answer, within: true })
      continue
    }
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
  if (row.kind === 'message') return row.within ? 'agent' : 'ahoy'
  if (row.kind === 'exchange') return 'ahoy'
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
