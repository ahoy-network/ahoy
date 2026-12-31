import { waitFor } from '@testing-library/react'

import { Conversation, type Kept } from '@/lib/conversation'
import { serveRoom } from '@/test/room'

const bodies = (c: Conversation) => c.snapshot().messages.map((m) => m.body)

async function started(room = serveRoom()) {
  const c = new Conversation('r-1')
  c.start('member')
  await waitFor(() => expect(c.snapshot().status).toBe('ready'))
  return { c, room }
}

describe('conversation', () => {
  it('catches up with everything that changed while the connection was down', async () => {
    const room = serveRoom()
    room.pageSize = 2
    room.say('one')
    room.say('two')
    const { c } = await started(room)

    for (const body of ['three', 'four', 'five']) room.say(body)
    room.change('msg-1', { body: 'one, edited' })
    room.change('msg-2', { body: '', deleted_at: '2026-01-02T12:30:00Z' })
    c.hear() // the start of a new connection
    await waitFor(() => expect(bodies(c)).toEqual(['one, edited', '', 'three', 'four', 'five']))
    expect(c.snapshot().seq).toBe(5)
  })

  it('does not miss what others wrote right before its own message', async () => {
    const { c, room } = await started()
    room.say('from bob')
    c.send('from ann')
    await waitFor(() => expect(bodies(c)).toEqual(['from ann']))
    c.hear(2)
    await waitFor(() => expect(bodies(c)).toEqual(['from bob', 'from ann']))
  })

  it('ignores notices of what it has already seen', async () => {
    const { c, room } = await started()
    room.say('one')
    c.hear(1)
    await waitFor(() => expect(bodies(c)).toEqual(['one']))
    const before = room.requests.length
    c.hear(1)
    expect(room.requests).toHaveLength(before)
  })

  it('keeps asking until the server answers', async () => {
    const { c, room } = await started()
    room.say('one')
    room.offline = true
    c.hear(1)
    await waitFor(() => expect(room.requests.filter((r) => r.includes('changes')).length).toBeGreaterThan(0))
    room.offline = false
    await waitFor(() => expect(bodies(c)).toEqual(['one']), { timeout: 3000 })
  })

  it('does not wait forever for an answer', async () => {
    const { c, room } = await started()
    vi.useFakeTimers()
    try {
      room.silent = true
      room.say('one')
      c.hear(1)
      c.send('two')
      await vi.advanceTimersByTimeAsync(1_000)
      room.silent = false
      await vi.advanceTimersByTimeAsync(20_000)
      expect(bodies(c)).toEqual(['one'])
      expect(c.snapshot().outbox).toMatchObject([{ body: 'two', error: { message: 'The server did not answer in time' } }])
    } finally {
      vi.useRealTimers()
    }
  })

  it('sends in order, and once even when the answer is lost', async () => {
    const { c, room } = await started()
    room.loseAnswer = true
    c.send('one')
    c.send('two')
    await waitFor(() => expect(c.snapshot().outbox).toMatchObject([{ body: 'one', error: { message: 'Failed to fetch' } }]))
    c.retry(c.snapshot().outbox[0]!.key)
    await waitFor(() => expect(c.snapshot().outbox).toEqual([]))
    expect(room.messages.map((m) => m.body)).toEqual(['one', 'two'])
    expect(bodies(c)).toEqual(['one', 'two'])
  })

  it('sees that a message arrived even when nobody retries', async () => {
    const { c, room } = await started()
    room.loseAnswer = true
    c.send('one')
    await waitFor(() => expect(c.snapshot().outbox[0]?.error).toBeTruthy())
    c.hear()
    await waitFor(() => expect(c.snapshot().outbox).toEqual([]))
    expect(bodies(c)).toEqual(['one'])
  })

  it('loads older messages without gaps', async () => {
    const room = serveRoom()
    room.pageSize = 2
    for (const body of ['one', 'two', 'three', 'four', 'five']) room.say(body)
    const { c } = await started(room)
    expect(c.snapshot()).toMatchObject({ from: 4, more: true })
    await c.loadOlder()
    await c.loadOlder()
    expect(bodies(c)).toEqual(['one', 'two', 'three', 'four', 'five'])
    expect(c.snapshot()).toMatchObject({ from: 1, more: false })
  })

  it('starts again when the role changes, since the actions change with it', async () => {
    const room = serveRoom()
    room.say('one')
    const { c } = await started(room)
    room.messages[0]!.actions = ['delete']
    c.stop()
    c.start('admin')
    await waitFor(() => expect(c.snapshot().messages[0]?.actions).toEqual(['delete']))
  })

  it('records once how far the caller has read', async () => {
    const room = serveRoom()
    room.say('one')
    const { c } = await started(room)
    c.markRead()
    await waitFor(() => expect(room.read).toBe(1))
    c.markRead()
    expect(room.requests.filter((r) => r.startsWith('PUT'))).toHaveLength(1)
  })

  describe('with what the device kept', () => {
    /** What a visit leaves, for the next one. */
    function device(kept?: Kept) {
      const shelf = {
        kept,
        get: () => shelf.kept,
        put: (value: () => Kept | undefined) => void (shelf.kept = value() ?? shelf.kept),
        drop: () => void (shelf.kept = undefined),
      }
      return shelf
    }

    async function visited() {
      const room = serveRoom()
      room.say('one')
      room.say('two')
      const shelf = device()
      const c = new Conversation('r-1', undefined, shelf)
      c.start('member')
      await waitFor(() => expect(shelf.kept?.messages).toHaveLength(2))
      c.stop()
      return { room, shelf }
    }

    it('opens at once, and then has only what the server says', async () => {
      const { room, shelf } = await visited()
      room.change('msg-1', { body: '', deleted_at: '2026-01-02T12:30:00Z' })
      room.say('three')
      const c = new Conversation('r-1', undefined, shelf)
      c.start('member')
      expect(c.snapshot().status).toBe('ready')
      expect(bodies(c)).toEqual(['one', 'two'])
      await waitFor(() => expect(bodies(c)).toEqual(['', 'two', 'three']))
      expect(JSON.stringify(shelf.kept)).not.toContain('"one"')
    })

    it('keeps what was sent while the server was still answering', async () => {
      const { room, shelf } = await visited()
      room.offline = true
      const c = new Conversation('r-1', undefined, shelf)
      c.start('member')
      c.merge([{ ...room.messages[0]!, id: 'mine', seq: 9, rev: 9, body: 'mine' }])
      room.say('three')
      room.offline = false
      await waitFor(() => expect(bodies(c)).toEqual(['one', 'two', 'three', 'mine']), { timeout: 3000 })
    })

    it('stays readable while the server cannot be reached', async () => {
      const { room, shelf } = await visited()
      room.offline = true
      const c = new Conversation('r-1', undefined, shelf)
      c.start('member')
      await waitFor(() => expect(room.requests.length).toBeGreaterThan(2))
      expect(c.snapshot().status).toBe('ready')
      room.offline = false
      room.say('three')
      await waitFor(() => expect(bodies(c)).toEqual(['one', 'two', 'three']), { timeout: 3000 })
    })

    it('shows nothing of it to someone with another role', async () => {
      const { shelf } = await visited()
      const c = new Conversation('r-1', undefined, shelf)
      c.start('observer')
      expect(c.snapshot().status).toBe('loading')
    })
  })
})
