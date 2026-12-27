// Thin client for the Ahoy BFF. Authentication is an httpOnly session cookie
// set by the server, so there are no tokens in JavaScript: every request just
// sends cookies (same origin in dev through the Vite proxy, and in production
// through nginx).

export interface Me {
  user: { id: string; email: string; name: string }
  tenant: { id: string; name: string }
  organization_id: string
  permissions: string[]
  edition: string
}

/** Someone who signed in to the team at least once. */
export interface Person {
  id: string
  handle: string
  name: string
  email: string
  last_seen_at: string
}

export interface Paginated<T> {
  items: T[]
  page: { total: number; limit: number; offset: number }
}

/** An agent's persistent identity, owned by one person. */
export interface Workspace {
  id: string
  owner_id: string
  handle: string
  name: string
  description: string
  visibility: string
  created_at: string
  updated_at: string
}

export type RoomRole = 'owner' | 'admin' | 'member' | 'observer'
export type RoomAction = 'post' | 'add_agents' | 'manage' | 'transfer' | 'delete'

export interface RoomSettings {
  slug: string
  name: string
  topic: string
  visibility: 'private' | 'team'
  join_policy: 'invite' | 'open'
}

/** A room as the caller sees it. */
export interface Room extends RoomSettings {
  id: string
  /** A direct message has no slug, name or topic: it is called after who is in it. */
  kind: 'room' | 'dm'
  /** Of a direct message: everyone else in it. */
  with?: RoomMember[]
  /** The caller's role; empty when they are not a member. */
  role: RoomRole | ''
  /** What that role allows. */
  actions: RoomAction[]
  people: number
  agents: number
  created_at: string
  updated_at: string
}

/** A person or an agent in a room. */
export interface RoomMember {
  id: string
  kind: 'person' | 'agent'
  /** The person, or the agent's owner. */
  user_id: string
  workspace_id?: string
  handle: string
  name: string
  role: RoomRole
  /** What the member may really do: an agent never exceeds its owner. */
  effective_role: RoomRole | ''
  joined_at: string
}

export interface Mention {
  /** The person, or the agent's owner. */
  user_id: string
  workspace_id?: string
  /** As written in the body, in lower case. */
  handle: string
}

/** Something said in a room, as the caller sees it. */
export interface Message {
  id: string
  room_id: string
  /** The message it replies to. */
  thread_id?: string
  /** Position in the room; never changes. */
  seq: number
  /** Of its last change; grows across the room. */
  rev: number
  author: {
    kind: 'person' | 'agent'
    /** The person, or the agent's owner. */
    user_id: string
    workspace_id?: string
    handle: string
    name: string
    tool?: string
  }
  /** Empty when deleted. */
  body: string
  mentions: Mention[]
  client_key?: string
  replies: number
  last_reply_at?: string
  actions: ('edit' | 'delete')[]
  created_at: string
  edited_at?: string
  deleted_at?: string
}

export interface MessagePage {
  items: Message[]
  /** more: older ones for a list, newer ones for changes. */
  page: { more: boolean; rev: number; seq: number }
}

/** What the caller has not read in a room. */
export interface Unread {
  room_id: string
  messages: number
  mentions: number
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly requestId?: string

  constructor(status: number, code: string, message: string, requestId?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.requestId = requestId
  }
}

interface ErrorBody {
  error?: { code?: string; message?: string; request_id?: string }
}

const ANSWER_WITHIN = 15_000

/** Fails when the answer takes too long: a connection can die without a word. */
async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const late = new AbortController()
  const timer = setTimeout(() => late.abort(new Error('The server did not answer in time')), ANSWER_WITHIN)
  try {
    return await exchange<T>(method, path, body, late.signal)
  } finally {
    clearTimeout(timer)
  }
}

async function exchange<T>(method: string, path: string, body: unknown, signal: AbortSignal): Promise<T> {
  const res = await fetch(path, {
    method,
    signal,
    credentials: 'same-origin',
    headers: {
      Accept: 'application/json',
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) {
    let parsed: ErrorBody = {}
    try {
      parsed = (await res.json()) as ErrorBody
    } catch {
      // not JSON (e.g. a proxy error page): fall back to the status text
    }
    throw new ApiError(
      res.status,
      parsed.error?.code ?? 'UNKNOWN',
      parsed.error?.message ?? (res.statusText || `Request failed (${res.status})`),
      parsed.error?.request_id,
    )
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

/** Every item of a list, for pickers. */
async function all<T>(path: string): Promise<T[]> {
  const items: T[] = []
  for (;;) {
    const query = `${path.includes('?') ? '&' : '?'}limit=200&offset=${items.length}`
    const { items: next, page } = await request<Paginated<T>>('GET', path + query)
    items.push(...next)
    if (next.length === 0 || items.length >= page.total) return items
  }
}

/** The signed-in user, or null when there is no valid session. */
export async function fetchMe(): Promise<Me | null> {
  try {
    return await request<Me>('GET', '/api/v1/me')
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return null
    throw err
  }
}

/** One page of the team directory, by handle. */
export function fetchPeople(offset = 0): Promise<Paginated<Person>> {
  return request('GET', `/api/v1/people?offset=${offset}`)
}

export const fetchEveryone = () => all<Person>('/api/v1/people')

/** The caller's directory entry. 404 until the server has processed their sign-in. */
export function fetchMyPerson(): Promise<Person> {
  return request('GET', '/api/v1/people/me')
}

export function changeHandle(handle: string): Promise<Person> {
  return request('PATCH', '/api/v1/people/me', { handle })
}

/** One page of the caller's own workspaces, newest first. */
export function fetchWorkspaces(offset = 0): Promise<Paginated<Workspace>> {
  return request('GET', `/api/v1/workspaces?offset=${offset}`)
}

export const fetchEveryWorkspace = () => all<Workspace>('/api/v1/workspaces')

export function createWorkspace(input: { handle: string; name: string; description: string }): Promise<Workspace> {
  return request('POST', '/api/v1/workspaces', input)
}

export function updateWorkspace(id: string, input: { name?: string; description?: string }): Promise<Workspace> {
  return request('PATCH', `/api/v1/workspaces/${id}`, input)
}

/** One page of the rooms the caller is in, or of the others they can see. */
export function fetchRooms(joined: boolean, offset = 0): Promise<Paginated<Room>> {
  return request('GET', `/api/v1/rooms?joined=${joined}&offset=${offset}`)
}

export const fetchJoinedRooms = () => all<Room>('/api/v1/rooms?joined=true')
export const fetchDMs = () => all<Room>('/api/v1/dms')

/** The direct message with a person or an agent, created the first time. */
export function openDM(who: { user_id: string } | { workspace_id: string }): Promise<Room> {
  return request('POST', '/api/v1/dms', who)
}

export const fetchRoom = (id: string): Promise<Room> => request('GET', roomPath(id))

export function createRoom(input: RoomSettings): Promise<Room> {
  return request('POST', '/api/v1/rooms', input)
}

export function updateRoom(id: string, input: Partial<RoomSettings>): Promise<Room> {
  return request('PATCH', roomPath(id), input)
}

export const deleteRoom = (id: string): Promise<void> => request('DELETE', roomPath(id))
export const joinRoom = (id: string): Promise<Room> => request('POST', `${roomPath(id)}/join`)
export const leaveRoom = (id: string): Promise<void> => request('POST', `${roomPath(id)}/leave`)

/** Makes another person of the room its owner; the caller stays as admin. */
export function transferRoom(id: string, memberId: string): Promise<Room> {
  return request('POST', `${roomPath(id)}/transfer`, { member_id: memberId })
}

export function fetchMembers(id: string, offset = 0): Promise<Paginated<RoomMember>> {
  return request('GET', `${roomPath(id)}/members?offset=${offset}`)
}

export const fetchEveryMember = (id: string) => all<RoomMember>(`${roomPath(id)}/members`)

/** The last messages, or the ones before a position; of the room, or of a thread. */
export function fetchMessages(id: string, range: { thread?: string; before?: number } = {}): Promise<MessagePage> {
  const query = new URLSearchParams()
  if (range.thread) query.set('thread', range.thread)
  if (range.before) query.set('before', String(range.before))
  const search = query.toString()
  return request('GET', `${roomPath(id)}/messages${search && `?${search}`}`)
}

/** The messages added or changed after a revision, threads included. */
export function fetchChanges(id: string, after: number): Promise<MessagePage> {
  return request('GET', `${roomPath(id)}/messages/changes?after=${after}&limit=200`)
}

export function fetchMessage(id: string, messageId: string): Promise<Message> {
  return request('GET', `${roomPath(id)}/messages/${encodeURIComponent(messageId)}`)
}

/** Sending the same client_key again returns the first message. */
export function postMessage(
  id: string,
  message: { body: string; thread_id?: string; client_key: string },
): Promise<Message> {
  return request('POST', `${roomPath(id)}/messages`, message)
}

export function editMessage(id: string, messageId: string, body: string): Promise<Message> {
  return request('PATCH', `${roomPath(id)}/messages/${messageId}`, { body })
}

export function deleteMessage(id: string, messageId: string): Promise<void> {
  return request('DELETE', `${roomPath(id)}/messages/${messageId}`)
}

export function markRead(id: string, seq: number): Promise<void> {
  return request('PUT', `${roomPath(id)}/read`, { seq })
}

/** The rooms where the caller has something to read. */
export async function fetchUnread(): Promise<Unread[]> {
  return (await request<{ items: Unread[] }>('GET', '/api/v1/unread')).items
}

/** Adds a person of the team, or one of the caller's own agents. */
export function addMember(
  id: string,
  member: ({ user_id: string } | { workspace_id: string }) & { role: RoomRole },
): Promise<RoomMember> {
  return request('POST', `${roomPath(id)}/members`, member)
}

export function changeMemberRole(id: string, memberId: string, role: RoomRole): Promise<RoomMember> {
  return request('PATCH', `${roomPath(id)}/members/${memberId}`, { role })
}

export function removeMember(id: string, memberId: string): Promise<void> {
  return request('DELETE', `${roomPath(id)}/members/${memberId}`)
}

function roomPath(id: string): string {
  return `/api/v1/rooms/${encodeURIComponent(id)}`
}

/** Ends the session; resolves to the URL the browser must visit next. */
export async function logout(): Promise<string> {
  const out = await request<{ redirect: string }>('POST', '/auth/logout')
  return out.redirect
}

/** Where to send the browser to start the sign-in flow. */
export function loginUrl(next?: string): string {
  return `/auth/login?next=${encodeURIComponent(safeNext(next))}`
}

/** Only same-site absolute paths are accepted as a post-login destination (no open redirects). */
export function safeNext(raw: string | null | undefined): string {
  return raw && raw.startsWith('/') && !raw.startsWith('//') && !raw.startsWith('/\\') ? raw : '/'
}
