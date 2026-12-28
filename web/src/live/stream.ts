const SILENCE = 50_000 // the server says something every 20 s
const OPENING = 10_000
const CHECK = 5_000
const RETRY_MIN = 1_000
const RETRY_MAX = 30_000
const LOST_AFTER = 3_000 // a routine reconnection is not worth telling

interface Connection {
  /** Whether nothing has arrived for a while. */
  lost?: (lost: boolean) => void
  /** The server answered, but did not open the stream. */
  refused?: () => void
}

/**
 * Listens to a stream of the server until the returned function is called. Only
 * while the page is visible: over HTTP/1.1 a browser opens six connections per
 * site, so as many forgotten tabs would leave none for the rest.
 */
export function stream(url: string, events: Record<string, (data: string) => void>, on: Connection = {}): () => void {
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
    on.lost?.(false)
  }
  const down = () => {
    telling ??= setTimeout(() => on.lost?.(true), LOST_AFTER)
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
    const opened = new EventSource(url)
    source = opened
    opened.onopen = up
    for (const name of ['alive', ...Object.keys(events)]) {
      opened.addEventListener(name, (e: MessageEvent<string>) => {
        heard = Date.now()
        events[name]?.(e.data)
      })
    }
    opened.onerror = () => {
      down()
      heard = Date.now()
      // The browser reconnects by itself, except after an answer it rejects.
      if (opened.readyState !== EventSource.CLOSED) return
      source = undefined
      on.refused?.()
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
