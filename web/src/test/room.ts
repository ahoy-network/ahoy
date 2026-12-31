import type { Message, MessagePage, Receipt } from '@/lib/api'
import { json } from '@/test/utils'

export function makeMessage(seq: number, overrides: Partial<Message> = {}): Message {
  return {
    id: `msg-${seq}`,
    room_id: 'r-1',
    seq,
    rev: seq,
    author: { kind: 'person', user_id: 'u-2', handle: 'bob', name: 'Bob' },
    body: `message ${seq}`,
    mentions: [],
    replies: 0,
    actions: [],
    created_at: '2026-01-02T12:00:00Z',
    ...overrides,
  }
}

interface Posted {
  body: string
  files?: string[]
  thread_id?: string
  client_key: string
  outside?: boolean
}

/** The messages of a room, r-1 unless said, as the server keeps them, answering fetch. */
export class FakeRoom {
  private readonly id: string
  messages: Message[] = []
  rev = 0
  read = 0
  /** Set to make every request fail before it reaches the server. */
  offline = false
  /** Set to leave every request without an answer. */
  silent = false
  /** Set to lose the answer of the next message sent, which does arrive. */
  loseAnswer = false
  pageSize = 50
  /** What became of each message in the agents' inboxes, by message id. */
  receipts: Record<string, Receipt[]> = {}
  readonly requests: string[] = []
  /** The messages as they were sent, also those sent again. */
  readonly posted: Posted[] = []

  constructor(id = 'r-1') {
    this.id = id
  }

  /** Someone else, by default, says something. */
  say(body: string, overrides: Partial<Message> = {}): Message {
    const root = this.messages.find((m) => m.id === overrides.thread_id)
    if (root) this.change(root.id, { replies: root.replies + 1 })
    const message = makeMessage(this.messages.length + 1, { body, rev: ++this.rev, ...overrides })
    this.messages.push(message)
    return message
  }

  change(id: string, patch: Partial<Message>): Message {
    const i = this.messages.findIndex((m) => m.id === id)
    return (this.messages[i] = { ...this.messages[i]!, ...patch, rev: ++this.rev })
  }

  /** Answers the requests about messages; undefined for any other. */
  answer(method: string, path: string, body: unknown): Response | undefined {
    const url = new URL(path, 'http://ahoy.test')
    const [, rest] = url.pathname.split(`/api/v1/rooms/${this.id}/`)
    if (!rest || !/^(messages|read)/.test(rest)) return undefined
    this.requests.push(`${method} ${rest}${url.search}`)
    if (this.offline) throw new TypeError('Failed to fetch')
    if (method === 'PUT') {
      this.read = (body as { seq: number }).seq
      return new Response(null, { status: 204 })
    }
    if (method === 'POST') {
      this.posted.push(body as Posted)
      return this.post(body as Posted)
    }
    const [, id, more] = rest.split('/')
    if (more === 'receipts') return json({ items: this.receipts[id!] ?? [] })
    if (method === 'PATCH') {
      const edited = { ...(body as { body: string }), edited_at: '2026-01-02T12:30:00Z' }
      return json(this.change(id!, edited))
    }
    if (method === 'DELETE') {
      this.change(id!, { body: '', actions: [], deleted_at: '2026-01-02T12:30:00Z' })
      return new Response(null, { status: 204 })
    }
    if (id === 'changes') {
      const after = Number(url.searchParams.get('after'))
      const changed = this.messages.filter((m) => m.rev > after).sort((a, b) => a.rev - b.rev)
      const items = changed.slice(0, this.pageSize)
      const more = changed.length > items.length
      return this.page(items, more, more ? items.at(-1)!.rev : this.rev)
    }
    if (id) return json(this.messages.find((m) => m.id === id))
    const before = Number(url.searchParams.get('before') ?? Infinity)
    const thread = url.searchParams.get('thread') ?? undefined
    const files = url.searchParams.has('files')
    const all = this.messages.filter((m) => (files ? !!m.files?.length : m.thread_id === thread) && m.seq < before)
    return this.page(all.slice(-this.pageSize), all.length > this.pageSize, this.rev)
  }

  private post({ body, files = [], thread_id, client_key }: Posted): Response {
    const sent =
      this.messages.find((m) => m.client_key === client_key) ??
      this.say(body, {
        thread_id,
        client_key,
        files: files.map((id) => ({ id, name: `${id}.txt`, size: 1 })),
        author: { kind: 'person', user_id: 'u-1', handle: 'ann', name: 'Ann' },
        actions: ['edit', 'delete'],
      })
    if (this.loseAnswer) {
      this.loseAnswer = false
      throw new TypeError('Failed to fetch')
    }
    return json(sent, 201)
  }

  private page(items: Message[], more: boolean, rev: number): Response {
    return json({ items, page: { more, rev, seq: this.messages.length } } satisfies MessagePage)
  }
}

/** Replaces fetch with a room alone. */
export function serveRoom(): FakeRoom {
  const room = new FakeRoom()
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init?: RequestInit) => {
      if (room.silent) {
        return new Promise<Response>((_, fail) => {
          init?.signal?.addEventListener('abort', () => fail(init.signal?.reason as Error))
        })
      }
      const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
      return room.answer(init?.method ?? 'GET', path, body) ?? json({}, 404)
    }),
  )
  return room
}
