import { ApiError, fetchChanges, fetchMessage, fetchMessages, markRead, postMessage, type FileInfo, type Message } from '@/lib/api'
import { coalesce } from '@/lib/coalesce'
import { Attachments, forget } from '@/lib/files'

const RETRY_MAX = 5_000

/** A message on its way to the server, or one that did not get there. */
export interface Outgoing {
  key: string
  body: string
  files: FileInfo[]
  thread?: string
  /** To who is outside of Ahoy in the thread, not only to the team. */
  outside?: boolean
  error: Error | null
}

/** A stretch of messages: all there is from a position to the end. */
interface Stretch {
  status: 'loading' | 'ready' | 'error'
  error: Error | null
  from: number
  /** There are older ones. */
  more: boolean
  loadingOlder: boolean
}

export interface ConversationState extends Stretch {
  /** Every known message by position, also outside the loaded stretches. */
  messages: Message[]
  /** Position of the last message of the room, threads included. */
  seq: number
  outbox: Outgoing[]
  threads: Record<string, Stretch>
}

const LOADING: Stretch = { status: 'loading', error: null, from: 0, more: false, loadingOlder: false }

/**
 * The messages of a room, kept up to date. Notices only say that something
 * changed; what changed is asked for from the last revision seen, so nothing is
 * missed however long the connection was down. Only those answers move that
 * revision: the reply to a sent message says nothing about what others wrote.
 */
export class Conversation {
  readonly room: string
  /** Unsent text, by thread; '' is the room itself. */
  readonly drafts = new Map<string, string>()
  private readonly attachments = new Map<string, Attachments>()

  private state: ConversationState = { ...LOADING, messages: [], seq: 0, outbox: [], threads: {} }
  private readonly known = new Map<string, Message>()
  private readonly listeners = new Set<() => void>()
  private readonly onRead: () => void
  private rev: number | null = null
  private role: string | null = null
  private epoch = 0
  private active = false
  private stale = false
  private loading = false
  private read = 0
  private sending: Promise<void> = Promise.resolve()

  constructor(room: string, onRead: () => void = () => {}) {
    this.room = room
    this.onRead = onRead
  }

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }

  readonly snapshot = () => this.state

  /** The files of what is being written there; '' is the room itself. */
  attached(place: string): Attachments {
    const held = this.attachments.get(place) ?? new Attachments()
    this.attachments.set(place, held)
    return held
  }

  /** Follows the room while it is on screen, as someone with that role. */
  start(role: string) {
    this.active = true
    if (this.role !== role) {
      // What the caller may do with each message depends on it.
      this.role = role
      this.reset()
    }
    this.hear()
  }

  stop() {
    this.active = false
  }

  /** Something changed: up to that revision, or nobody knows how much. */
  hear(rev?: number) {
    if (!this.active || (rev !== undefined && this.rev !== null && rev <= this.rev)) return
    this.stale = true
    if (this.rev === null) void this.load()
    else this.catchUp()
  }

  async load() {
    if (this.loading) return
    this.loading = true
    const epoch = this.epoch
    this.set({ status: 'loading', error: null })
    this.stale = false
    try {
      const { items, page } = await fetchMessages(this.room)
      if (epoch === this.epoch) {
        this.rev = page.rev
        this.merge(items, { status: 'ready', from: items[0]?.seq ?? 0, more: page.more, seq: page.seq })
      }
    } catch (err) {
      if (epoch === this.epoch) this.set({ status: 'error', error: err as Error })
    } finally {
      this.loading = false
    }
    if (epoch !== this.epoch) await this.load()
    else if (this.stale && this.rev !== null) this.catchUp()
  }

  async loadOlder(thread?: string) {
    const stretch = thread ? this.state.threads[thread] : this.state
    if (!stretch || !stretch.more || stretch.loadingOlder) return
    const epoch = this.epoch
    const patch = (p: Partial<Stretch>) => (thread ? this.withThread(thread, p) : p)
    this.set(patch({ loadingOlder: true, error: null }))
    try {
      const { items, page } = await fetchMessages(this.room, { thread, before: stretch.from })
      if (epoch !== this.epoch) return
      this.merge(items, patch({ loadingOlder: false, from: items[0]?.seq ?? stretch.from, more: page.more }))
    } catch (err) {
      if (epoch === this.epoch) this.set(patch({ loadingOlder: false, error: err as Error }))
    }
  }

  async openThread(id: string) {
    const thread = this.state.threads[id]
    if (thread && thread.status !== 'error') return
    const epoch = this.epoch
    this.set(this.withThread(id, LOADING))
    try {
      const [root, { items, page }] = await Promise.all([
        this.known.get(id) ?? fetchMessage(this.room, id),
        fetchMessages(this.room, { thread: id }),
      ])
      if (epoch !== this.epoch) return
      this.merge([root, ...items], this.withThread(id, { status: 'ready', from: items[0]?.seq ?? 0, more: page.more }))
    } catch (err) {
      if (epoch === this.epoch) this.set(this.withThread(id, { status: 'error', error: err as Error }))
    }
  }

  /** Sends in the order written. */
  send(body: string, thread?: string, files: FileInfo[] = [], outside?: boolean) {
    const item: Outgoing = { key: newKey(), body, files, thread, outside, error: null }
    this.set({ outbox: [...this.state.outbox, item] })
    this.deliver(item)
  }

  /** Sends again with the same key, so it cannot end up there twice. */
  retry(key: string) {
    const item = this.state.outbox.find((o) => o.key === key)
    if (!item?.error) return
    this.fail(key, null)
    this.deliver(item)
  }

  discard(key: string) {
    for (const f of this.state.outbox.find((o) => o.key === key)?.files ?? []) forget(f.id)
    this.set({ outbox: this.state.outbox.filter((o) => o.key !== key) })
  }

  /** Adds messages, keeping the latest revision of each. */
  merge(messages: Message[], patch: Partial<ConversationState> = {}) {
    for (const m of messages) {
      const held = this.known.get(m.id)
      if (!held || m.rev >= held.rev) this.known.set(m.id, m)
    }
    const arrived = new Set(messages.map((m) => m.client_key))
    this.set({
      ...patch,
      messages: [...this.known.values()].sort((a, b) => a.seq - b.seq),
      outbox: this.state.outbox.filter((o) => !arrived.has(o.key)),
    })
  }

  /** Records that the caller has seen everything there is. */
  markRead() {
    if (this.state.seq > this.read) this.sendRead()
  }

  private readonly sendRead = coalesce(async () => {
    const { seq } = this.state
    if (seq <= this.read) return
    try {
      await markRead(this.room, seq)
      this.read = seq
      this.onRead()
    } catch {
      // the next message, or coming back to the room, tries again
    }
  })

  private readonly catchUp = coalesce(async () => {
    for (let failures = 0; this.active && this.rev !== null; ) {
      const epoch = this.epoch
      try {
        this.stale = false
        const { items, page } = await fetchChanges(this.room, this.rev)
        if (epoch !== this.epoch) return
        this.rev = page.rev
        this.merge(items, { seq: Math.max(this.state.seq, page.seq) })
        if (!page.more) return
        failures = 0
      } catch (err) {
        if (err instanceof ApiError && err.status < 500) return // no longer in the room
        await new Promise((done) => setTimeout(done, Math.min(500 * 2 ** failures++, RETRY_MAX)))
      }
    }
  })

  private deliver({ key, body, files, thread, outside }: Outgoing) {
    this.sending = this.sending.then(async () => {
      try {
        this.merge([await postMessage(this.room, { body, files: files.map((f) => f.id), thread_id: thread, client_key: key, outside })])
      } catch (err) {
        this.fail(key, err as Error)
      }
    })
  }

  private fail(key: string, error: Error | null) {
    this.set({ outbox: this.state.outbox.map((o) => (o.key === key ? { ...o, error } : o)) })
  }

  private withThread(id: string, patch: Partial<Stretch>): Partial<ConversationState> {
    const { threads } = this.state
    return { threads: { ...threads, [id]: { ...(threads[id] ?? LOADING), ...patch } } }
  }

  private reset() {
    this.epoch++
    this.known.clear()
    this.rev = null
    this.set({ ...LOADING, messages: [], threads: {} })
  }

  private set(patch: Partial<ConversationState>) {
    this.state = { ...this.state, ...patch }
    for (const listener of this.listeners) listener()
  }
}

/** crypto.randomUUID only exists over https. */
function newKey(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')
}
