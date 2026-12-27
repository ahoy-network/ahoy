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
export type RoomAction = 'add_agents' | 'manage' | 'transfer' | 'delete'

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

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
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
    const { items: next, page } = await request<Paginated<T>>('GET', `${path}?limit=200&offset=${items.length}`)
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
