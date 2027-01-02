import { ApiError, fetchChanges, fetchMessage, fetchMessages, markRead, postMessage, type FileInfo, type Message } from '@/lib/api'
import { coalesce } from '@/lib/coalesce'
import { Attachments, forget } from '@/lib/files'
import { isOut, type Shelf } from '@/lib/seen'

const RETRY_MAX = 5_000
const KEPT = 50 // messages of each room that a phone opens with

/** A message on its way to the server, or one that did not get there. */
export interface Outgoing {
  key: string
  body: string
  files: FileInfo[]
  thread?: string
  /** To who is outside of Ahoy in the thread, not only to the team. */
  outside?: boolean
  /** To one's own agent: in the middle of what it does, not when it ends. */
  steer?: boolean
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

/** The end of a conversation, as the device keeps it. */
export interface Kept {
  role: string
  seq: number
  from: number
  more: boolean
  messages: Message[]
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
  private readonly onRead: (thread?: string) => void
  private readonly shelf?: Shelf
  /** What is shown comes from the device, until the server answers. */
  private restored: Message[] | null = null
  private waiting: (() => void)[] = []
  private rev: number | null = null
  private role: string | null = null
  private epoch = 0
  private active = false
  private stale = false
  private loading = false
  private seen = 0
  private read = 0
  private readingThread?: string
  private sending: Promise<void> = Promise.resolve()

  constructor(room: string, onRead: (thread?: string) => void = () => {}, shelf?: Shelf) {
    this.room = room
    this.onRead = onRead
    this.shelf = shelf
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
      const first = this.role === null
      this.role = role
      this.reset()
      if (first) this.restore()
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
    if (!this.restored) this.set({ status: 'loading', error: null })
    this.stale = false
    for (let failures = 0; ; ) {
      try {
        const { items, page } = await fetchMessages(this.room)
        if (epoch !== this.epoch) break
        this.rev = page.rev
        this.replace()
        this.merge(items, { status: 'ready', from: items[0]?.seq ?? 0, more: page.more, seq: page.seq })
        break
      } catch (err) {
        if (epoch !== this.epoch) break
        if (this.restored && !(err instanceof ApiError && err.status < 500)) {
          // What was seen last is still worth reading.
          await new Promise((done) => setTimeout(done, Math.min(500 * 2 ** failures++, RETRY_MAX)))
          if (this.active && epoch === this.epoch) continue
          break
        }
        if (isOut(err)) this.shelf?.drop()
        this.replace()
        this.set({ status: 'error', error: err as Error })
        break
      }
    }
    this.loading = false
    if (epoch !== this.epoch) await this.load()
    else if (this.stale && this.rev !== null) this.catchUp()
    else if (this.rev === null && this.restored && this.active) await this.load()
  }

  async loadOlder(thread?: string) {
    await this.fresh()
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
    await this.fresh()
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
  send(body: string, thread?: string, files: FileInfo[] = [], { outside, steer }: Pick<Outgoing, 'outside' | 'steer'> = {}) {
    const item: Outgoing = { key: newKey(), body, files, thread, outside, steer, error: null }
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

  /** Records that the caller has seen a thread to its end. The room does not do it: it only shows that there is one. */
  async markThreadRead(id: string) {
    const root = this.known.get(id)
    const last = this.state.messages.filter((m) => m.thread_id === id).at(-1)
    if (!root?.thread?.unread || !last || this.readingThread === last.id) return
    this.readingThread = last.id
    try {
      await markRead(this.room, last.seq, id)
      this.sawThreads(id, last.seq)
      this.onRead(id)
    } catch {
      this.readingThread = undefined // the next reply, or opening it again, tries again
    }
  }

  /** A thread, or all of them, was read up to there. */
  sawThreads(id?: string, seq = Infinity) {
    const seen = [...this.known.values()].filter((m) => m.thread?.unread && (!id || m.id === id) && m.thread.last.seq <= seq)
    if (!seen.length) return
    for (const m of seen) this.known.set(m.id, { ...m, thread: { ...m.thread!, unread: 0 } })
    this.merge([])
  }

  /** Records that the caller has seen what there is outside of the threads, or up to there. */
  markRead(seq = this.state.seq) {
    this.seen = Math.max(this.seen, seq)
    if (this.seen > this.read) this.sendRead()
  }

  private readonly sendRead = coalesce(async () => {
    const { seen: seq } = this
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
        if (isOut(err)) this.shelf?.drop()
        if (err instanceof ApiError && err.status < 500) return // no longer in the room
        await new Promise((done) => setTimeout(done, Math.min(500 * 2 ** failures++, RETRY_MAX)))
      }
    }
  })

  private deliver({ key, body, files, thread, outside, steer }: Outgoing) {
    this.sending = this.sending.then(async () => {
      try {
        this.merge([await postMessage(this.room, { body, files: files.map((f) => f.id), thread_id: thread, client_key: key, outside, steer })])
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

  private restore() {
    const kept = this.shelf?.get()
    if (!kept || kept.role !== this.role) return
    this.restored = kept.messages
    this.merge(kept.messages, { status: 'ready', from: kept.from, more: kept.more, seq: kept.seq })
  }

  /** What came from the device gives way to what the server says, so that nothing deleted or renamed is left of it. */
  private replace() {
    if (!this.restored) return
    // What was sent meanwhile came from the server, and stays.
    for (const m of this.restored) if (this.known.get(m.id) === m) this.known.delete(m.id)
    this.restored = null
    for (const go of this.waiting.splice(0)) go()
  }

  private fresh(): Promise<void> | undefined {
    return this.restored ? new Promise((done) => this.waiting.push(done)) : undefined
  }

  private kept(): Kept | undefined {
    const { status, from, more, seq, messages } = this.state
    if (this.rev === null || status !== 'ready' || !this.role) return undefined
    const all = messages.filter((m) => m.seq >= from && !m.thread_id)
    const end = all.slice(-KEPT)
    const cut = end.length < all.length
    return { role: this.role, seq, from: cut ? end[0]!.seq : from, more: more || cut, messages: end }
  }

  private reset() {
    this.epoch++
    this.replace()
    this.known.clear()
    this.rev = null
    this.set({ ...LOADING, messages: [], threads: {} })
  }

  private set(patch: Partial<ConversationState>) {
    this.state = { ...this.state, ...patch }
    if (patch.messages && this.rev !== null) this.shelf?.put(() => this.kept())
    for (const listener of this.listeners) listener()
  }
}

/** crypto.randomUUID only exists over https. */
function newKey(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')
}
