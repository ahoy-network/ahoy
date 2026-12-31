import type { QueryClient, QueryKey } from '@tanstack/react-query'

import { everyoneKey, teamAgentsKey } from '@/lib/agents'
import { accountKey, ApiError, glancesKey, type Account, type Me, type Room } from '@/lib/api'
import type { Kept } from '@/lib/conversation'
import { isApp } from '@/lib/install'
import { isTouch } from '@/lib/media'
import { myPersonKey } from '@/lib/people'
import { picturesKey } from '@/lib/pictures'
import { latestKey, roomKeys, unreadKey } from '@/lib/rooms'
import { currentServer, lastServer, serverPath } from '@/lib/server'

// What a phone keeps of what was last seen, so that Ahoy opens with it while it
// asks for what is new. A computer keeps nothing: it may be of several people.
// Signing out erases it, and so does a session that ended.

const STORE = 'seen'
const WAIT = 400 // milliseconds to open without it, if the phone does not answer
const ERASE = 3_000 // milliseconds that signing out waits for it to be erased
const REST = 800 // milliseconds between one write and the next
const ROOMS = 40
const DAYS = 30

interface Entry {
  /** server/query/key or server/room/id */
  id: string
  at: number
  value: unknown
}

let server = ''
let closed = true
let held = new Map<string, Entry>()
// What this page has kept, besides what it found.
const written = new Set<string>()
let changed = new Map<string, (() => unknown) | null>()
let timer: ReturnType<typeof setTimeout> | undefined

const ME: QueryKey = ['me']
const KEPT = [ME, accountKey, glancesKey, roomKeys.joined, roomKeys.dms, unreadKey, latestKey, teamAgentsKey, everyoneKey, myPersonKey, picturesKey].map((k) =>
  JSON.stringify(k),
)

/** Only what the first screens need. Never keys, invitations or settings. */
function keeps(key: QueryKey): boolean {
  if (KEPT.includes(JSON.stringify(key))) return true
  if (key[0] === 'agent-dm') return true
  return key[0] === 'rooms' && key[1] === 'detail' && (key.length === 3 || key[4] === 'all')
}

const queryId = (key: QueryKey, of = server) => `${of}/query/${JSON.stringify(key)}`
const roomId = (room: string) => `${server}/room/${room}`
const within = (of: string) => IDBKeyRange.bound(`${of}/`, `${of}/\uffff`)

const canKeep = () => typeof indexedDB !== 'undefined' && (isApp() || isTouch())

const answer = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error ?? new Error('IndexedDB'))
  })

let opened: Promise<IDBDatabase> | undefined
function database(): Promise<IDBDatabase> {
  opened ??= (() => {
    const request = indexedDB.open('ahoy', 1)
    request.onupgradeneeded = () => request.result.createObjectStore(STORE, { keyPath: 'id' })
    return answer(request)
  })()
  return opened
}

const store = async (mode: IDBTransactionMode) => (await database()).transaction(STORE, mode).objectStore(STORE)

const orNothing = <T>(work: Promise<T>, wait = WAIT) =>
  Promise.race([work.catch(() => undefined), new Promise<undefined>((done) => setTimeout(() => done(undefined), wait))])

/** Reads what there is before the first page is drawn. Without a server in the address, it goes to the last one. */
export async function startSeen(): Promise<void> {
  if (!canKeep()) return
  const last = window.location.pathname === '/' ? lastServer() : null
  const target = currentServer() || last
  if (!target) return
  const entries = await orNothing(store('readonly').then((s) => answer<Entry[]>(s.getAll(within(target)))))
  if (!entries) return
  const found = new Map(entries.map((e) => [e.id, e]))
  const known = found.has(queryId(ME, target))
  // Only to one that was seen here: any other is looked for, as always.
  if (last && known) window.history.replaceState(null, '', serverPath('/', last) + window.location.search + window.location.hash)
  if (!currentServer()) return
  server = target
  closed = false
  if (known) {
    held = found
    tidy(entries)
  } else {
    // Nobody knows whose it is, and the next one here must not find it.
    for (const e of entries) drop(e.id)
  }
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') void write()
  })
}

/** Forgets the conversations that nobody has opened in long. */
function tidy(entries: Entry[]): void {
  const old = Date.now() - DAYS * 86_400_000
  const rooms = entries.filter((e) => e.id.startsWith(`${server}/room/`)).sort((a, b) => b.at - a.at)
  for (const e of new Set([...entries.filter((e) => e.at < old), ...rooms.slice(ROOMS)])) drop(e.id)
}

function put(id: string, value: () => unknown): void {
  if (closed) return
  written.add(id)
  changed.set(id, value)
  timer ??= setTimeout(() => void write(), REST)
}

function drop(id: string): void {
  if (closed) return
  held.delete(id)
  written.delete(id)
  changed.set(id, null)
  timer ??= setTimeout(() => void write(), REST)
}

async function write(): Promise<void> {
  clearTimeout(timer)
  timer = undefined
  if (closed || changed.size === 0) return
  const now = [...changed]
  changed = new Map()
  try {
    const seen = await store('readwrite')
    if (closed) return // signed out meanwhile
    for (const [id, value] of now) {
      const what = value?.()
      if (what) seen.put({ id, at: Date.now(), value: what })
      else if (!value) seen.delete(id)
    }
  } catch {
    // Without space, or in a private window: Ahoy opens as it always did.
  }
}

/** Forgets everything, or what is of one server, and keeps nothing else until the next page. Says whether it could. */
export async function eraseSeen(of?: string): Promise<boolean> {
  closed = true
  changed.clear()
  held.clear()
  if (!canKeep()) return true
  return (await orNothing(store('readwrite').then((s) => answer(of ? s.delete(within(of)) : s.clear())).then(() => true), ERASE)) ?? false
}

/** Forgets the servers that the person has left. */
async function onlyOf({ teams }: Account): Promise<void> {
  const mine = new Set(teams.map((t) => t.slug))
  const seen = await store('readwrite')
  for (const id of await answer(seen.getAllKeys())) if (!mine.has(String(id).split('/')[0]!)) seen.delete(id)
}

/** Whether what was kept is of someone else, who did not sign out. */
export function isOfAnother(user: string): boolean {
  const me = held.get(queryId(ME))?.value as Me | undefined
  return !!me && me.user.id !== user
}

/** Gives the client what was kept, to show and to ask for again, and keeps what it learns. */
export function keepQueries(client: QueryClient): void {
  if (closed) return
  const prefix = queryId([]).slice(0, -2)
  for (const { id, value } of held.values()) {
    if (id.startsWith(prefix)) client.setQueryData(JSON.parse(id.slice(prefix.length)) as QueryKey, value)
  }
  void client.invalidateQueries({ refetchType: 'none' })
  client.getQueryCache().subscribe((event) => {
    if (event.type !== 'updated' || !keeps(event.query.queryKey)) return
    const id = queryId(event.query.queryKey)
    const { data } = event.query.state
    if (event.action.type === 'success') {
      if (data) put(id, () => data)
      if (event.query.queryKey[1] === 'list') leave(client)
      if (data && id === queryId(accountKey)) void onlyOf(data as Account).catch(() => {})
    } else if (event.action.type === 'error' && isOut(event.action.error)) drop(id)
  })
}

/** Whoever asked may not see it, or it is not there any more. */
export const isOut = (error: unknown) => error instanceof ApiError && (error.status === 403 || error.status === 404)

/** Forgets what was said where the person no longer is. */
function leave(client: QueryClient): void {
  const lists = [roomKeys.joined, roomKeys.dms].map((key) => client.getQueryState<Room[]>(key))
  if (lists.some((l) => !l?.data || l.isInvalidated)) return
  const rooms = new Set(lists.flatMap((l) => l?.data?.map((r) => roomId(r.id)) ?? []))
  for (const id of [...held.keys(), ...written]) if (id.startsWith(roomId('')) && !rooms.has(id)) drop(id)
}

/** Where a conversation keeps its last messages. */
export interface Shelf {
  get: () => Kept | undefined
  put: (value: () => Kept | undefined) => void
  drop: () => void
}

export function shelf(room: string): Shelf {
  const id = roomId(room)
  return {
    get: () => held.get(id)?.value as Kept | undefined,
    put: (value) => put(id, value),
    drop: () => drop(id),
  }
}
