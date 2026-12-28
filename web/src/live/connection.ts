const SILENCE = 50_000 // the server says something every 20 s
const OPENING = 10_000
const CHECK = 5_000
const RETRY_MIN = 1_000
const RETRY_MAX = 30_000
const LOST_AFTER = 3_000 // a routine reconnection is not worth telling

export interface LiveEvents {
  /** Anything may have changed: the start of every connection. */
  sync: () => void
  /** The caller's rooms, or who is in them, changed. */
  rooms: () => void
  /** The conversation of a room reached that revision. */
  messages: (room: string, rev: number) => void
  /** What the caller's agents were sent changed. */
  inbox: () => void
  /** The context of a room, or of an agent of the caller, changed. */
  context: () => void
  /** Which agents of the caller are connected changed. */
  agents: () => void
  /** What an agent the caller sees is doing changed. */
  activity: () => void
  /** Whether updates have stopped arriving for a while. */
  lost: (lost: boolean) => void
  /** The server answered, but did not open the stream. */
  refused: () => void
}

/**
 * Listens to the server's notices until the returned function is called. Only
 * while the page is visible: over HTTP/1.1 a browser opens six connections per
 * site, so as many forgotten tabs would leave none for the rest.
 */
export function connect(on: LiveEvents): () => void {
  let source: EventSource | undefined
  let retry: ReturnType<typeof setTimeout> | undefined
  let telling: ReturnType<typeof setTimeout> | undefined
  let failures = 0
  let heard = Date.now()

  const up = () => {
    heard = Date.now()
    failures = 0
    clearTimeout(telling)
    telling = undefined
    on.lost(false)
  }
  const down = () => {
    telling ??= setTimeout(() => on.lost(true), LOST_AFTER)
  }
  const close = () => {
    clearTimeout(retry)
    source?.close()
    source = undefined
  }
  const open = () => {
    close()
    if (document.visibilityState === 'hidden') return
    heard = Date.now()
    const stream = new EventSource('/api/v1/stream')
    source = stream
    const listen = (name: string, then: (data: string) => void) =>
      stream.addEventListener(name, (e: MessageEvent<string>) => {
        heard = Date.now()
        then(e.data)
      })
    stream.onopen = up
    listen('alive', () => {})
    listen('sync', () => on.sync())
    listen('rooms', () => on.rooms())
    listen('inbox', () => on.inbox())
    listen('context', () => on.context())
    listen('agents', () => on.agents())
    listen('activity', () => on.activity())
    listen('messages', (data) => {
      const { room_id, rev } = JSON.parse(data) as { room_id: string; rev: number }
      on.messages(room_id, rev)
    })
    stream.onerror = () => {
      down()
      heard = Date.now()
      // The browser reconnects by itself, except after an answer it rejects.
      if (stream.readyState !== EventSource.CLOSED) return
      source = undefined
      on.refused()
      const wait = Math.min(RETRY_MIN * 2 ** failures++, RETRY_MAX)
      clearTimeout(retry)
      retry = setTimeout(open, wait * (0.5 + Math.random() / 2))
    }
  }
  // A connection can die without a word, as when a laptop sleeps.
  const watch = setInterval(() => {
    if (!source) return
    const patience = source.readyState === EventSource.OPEN ? SILENCE : OPENING
    if (Date.now() - heard <= patience) return
    down()
    open()
  }, CHECK)
  const onVisibility = () => {
    clearTimeout(telling)
    telling = undefined
    open()
  }
  window.addEventListener('online', open)
  document.addEventListener('visibilitychange', onVisibility)
  open()

  return () => {
    close()
    clearTimeout(telling)
    clearInterval(watch)
    window.removeEventListener('online', open)
    document.removeEventListener('visibilitychange', onVisibility)
  }
}
