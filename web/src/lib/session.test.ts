import type { SessionEntry } from '@/lib/session'
import { apply, lasted, rowsOf, toolName, type Session } from '@/lib/session'
import { makeMessage } from '@/test/room'

const entry = (id: string, over: Partial<SessionEntry> = {}): SessionEntry => ({
  id,
  kind: 'answer',
  at: '2026-01-02T12:00:00Z',
  ...over,
})
const empty: Session = { status: 'asking', title: '', more: false, entries: [], doing: { what: '' } }
const none = { view: 'v', status: 'shown', doing: { what: '' } } as const

describe('an update of a session', () => {
  it('adds what is new and replaces what changed', () => {
    const first = apply(empty, {
      ...none,
      reset: true,
      more: true,
      title: 'The launch',
      entries: [entry('a'), entry('b', { kind: 'tool', state: 'running' })],
    })
    const then = apply(first, { ...none, entries: [entry('b', { kind: 'tool', state: 'done' }), entry('c')] })
    expect(then.entries.map((e) => [e.id, e.state])).toEqual([
      ['a', undefined],
      ['b', 'done'],
      ['c', undefined],
    ])
    expect(then.more).toBe(true)
    expect(first.entries).toHaveLength(2)
    expect(apply(then, { ...none, reset: true, entries: [entry('z')] }).entries.map((e) => e.id)).toEqual(['z'])
  })
})

describe('the rows of a session', () => {
  const at = (minute: number) => `2026-01-02T12:0${minute}:00Z`
  const kinds = (rows: ReturnType<typeof rowsOf>) => rows.map((r) => `${r.kind} ${r.id}`)

  it('put messages where they were said, and tools in a row together', () => {
    const entries = [
      entry('a', { at: at(1) }),
      entry('t1', { kind: 'tool', at: at(2) }),
      entry('t2', { kind: 'tool', at: at(3) }),
      entry('t3', { kind: 'tool', at: at(5) }),
    ]
    const messages = [makeMessage(1, { created_at: at(0) }), makeMessage(2, { created_at: at(4) }), makeMessage(3, { created_at: at(6) })]
    const rows = rowsOf(messages, { entries, more: false })
    expect(kinds(rows)).toEqual(['message msg-1', 'entry a', 'tools t1', 'message msg-2', 'tools t3', 'message msg-3'])
    expect(rows[2]).toMatchObject({ tools: [{ id: 't1' }, { id: 't2' }] })
    // The start of the session is not loaded: a message from before it would seem to follow nothing.
    expect(kinds(rowsOf(messages, { entries, more: true }))[0]).toBe('entry a')
    expect(kinds(rowsOf(messages))).toEqual(['message msg-1', 'message msg-2', 'message msg-3'])
  })
})

describe('the words of a session', () => {
  it('name a tool and say how long', () => {
    expect(toolName('Bash')).toBe('Bash')
    expect(toolName('mcp__ahoy__send_message')).toBe('ahoy · send message')
    expect([lasted(1200), lasted(12_400), lasted(185_000), lasted(3_900_000)]).toEqual(['1.2 s', '12 s', '3 min', '1 h 5 min'])
  })
})
