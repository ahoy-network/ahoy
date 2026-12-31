import { connect, type LiveEvents } from '@/live/connection'
import { FakeEventSource } from '@/test/eventSource'

describe('live connection', () => {
  const on = { sync: vi.fn(), rooms: vi.fn(), messages: vi.fn(), inbox: vi.fn(), context: vi.fn(), agents: vi.fn(), activity: vi.fn(), people: vi.fn(), presence: vi.fn(), team: vi.fn(), lost: vi.fn(), refused: vi.fn() } satisfies LiveEvents
  let stop: () => void

  beforeEach(() => {
    vi.useFakeTimers()
    Object.values(on).forEach((f) => f.mockReset())
    stop = connect(on)
  })
  afterEach(() => {
    stop()
    vi.useRealTimers()
  })

  it('passes the notices on', () => {
    FakeEventSource.last.open()
    expect(on.sync).toHaveBeenCalledOnce()
    FakeEventSource.last.say('rooms')
    FakeEventSource.last.say('messages', { room_id: 'r-1', rev: 7 })
    FakeEventSource.last.say('inbox')
    FakeEventSource.last.say('agents')
    FakeEventSource.last.say('activity')
    FakeEventSource.last.say('people')
    FakeEventSource.last.say('presence')
    FakeEventSource.last.say('context')
    expect(on.rooms).toHaveBeenCalledOnce()
    expect(on.inbox).toHaveBeenCalledOnce()
    expect(on.agents).toHaveBeenCalledOnce()
    expect(on.activity).toHaveBeenCalledOnce()
    expect(on.people).toHaveBeenCalledOnce()
    expect(on.presence).toHaveBeenCalledOnce()
    expect(on.context).toHaveBeenCalledOnce()
    expect(on.messages).toHaveBeenCalledWith('r-1', 7)
  })

  it('leaves a broken connection to the browser, and tells only when it lasts', () => {
    const stream = FakeEventSource.last
    stream.open()
    stream.fail()
    vi.advanceTimersByTime(1_000)
    stream.open()
    vi.advanceTimersByTime(10_000)
    expect(on.lost).not.toHaveBeenCalledWith(true)
    stream.fail()
    vi.advanceTimersByTime(4_000)
    expect(on.lost).toHaveBeenLastCalledWith(true)
    stream.open()
    expect(on.lost).toHaveBeenLastCalledWith(false)
    expect(FakeEventSource.last).toBe(stream)
  })

  it('tries again by itself when the server refuses', () => {
    const stream = FakeEventSource.last
    stream.fail(true)
    expect(on.refused).toHaveBeenCalledOnce()
    vi.advanceTimersByTime(1_000)
    expect(FakeEventSource.last).not.toBe(stream)
  })

  it('replaces a connection that went silent', () => {
    const stream = FakeEventSource.last
    stream.open()
    for (let i = 0; i < 6; i++) {
      vi.advanceTimersByTime(20_000)
      stream.say('alive')
    }
    expect(FakeEventSource.last).toBe(stream)
    vi.advanceTimersByTime(60_000)
    expect(FakeEventSource.last).not.toBe(stream)
    expect(stream.readyState).toBe(FakeEventSource.CLOSED)
  })

  it('does not wait long for a connection that does not open', () => {
    const first = FakeEventSource.last
    vi.advanceTimersByTime(16_000)
    const second = FakeEventSource.last
    expect(second).not.toBe(first)
    second.open()
    vi.advanceTimersByTime(20_000)
    expect(FakeEventSource.last).toBe(second)
    second.fail() // the browser tries again, and gets no answer
    vi.advanceTimersByTime(16_000)
    expect(FakeEventSource.last).not.toBe(second)
  })

  it('comes back at once when the network does', () => {
    const stream = FakeEventSource.last
    window.dispatchEvent(new Event('online'))
    expect(FakeEventSource.last).not.toBe(stream)
  })

  it('holds no connection while the page is hidden', () => {
    const show = (state: DocumentVisibilityState) => {
      vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(state)
      document.dispatchEvent(new Event('visibilitychange'))
    }
    const stream = FakeEventSource.last
    stream.open()
    stream.fail()
    show('hidden')
    expect(stream.readyState).toBe(FakeEventSource.CLOSED)
    vi.advanceTimersByTime(120_000)
    window.dispatchEvent(new Event('online'))
    expect(FakeEventSource.last).toBe(stream)
    expect(on.lost).not.toHaveBeenCalledWith(true)
    show('visible')
    FakeEventSource.last.open()
    expect(on.sync).toHaveBeenCalledTimes(2)
  })

  it('stops for good', () => {
    const stream = FakeEventSource.last
    stop()
    expect(stream.readyState).toBe(FakeEventSource.CLOSED)
    vi.advanceTimersByTime(120_000)
    window.dispatchEvent(new Event('online'))
    expect(FakeEventSource.last).toBe(stream)
  })
})
