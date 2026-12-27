import type { RoomMember } from '@/lib/api'
import { mentionAt, piecesOf, suggest } from '@/lib/mentions'

const bob = { user_id: 'u-2', handle: 'bob' }
const bot = { user_id: 'u-2', workspace_id: 'w-2', handle: 'bob/laptop' }

describe('piecesOf', () => {
  const show = (body: string) => piecesOf(body, [bob, bot]).map((p) => (p.kind === 'text' ? p.text : `[${p.text}]`))

  it.each([
    ['hi @Bob, ask @bob/laptop.', ['hi ', '[@Bob]', ', ask ', '[@bob/laptop]', '.']],
    ['@bob @bob', ['[@bob]', ' ', '[@bob]']],
    ['@eve and mail@bob', ['@eve and mail@bob']],
    ['see https://a.test/x?y=1.', ['see ', '[https://a.test/x?y=1]', '.']],
    ['(https://a.test/@bob)', ['(', '[https://a.test/@bob]', ')']],
    ['https://a.test/x_(y)', ['[https://a.test/x_(y)]']],
    ['javascript:alert(1) <b>', ['javascript:alert(1) <b>']],
  ])('%s', (body, want) => expect(show(body)).toEqual(want))
})

describe('mentionAt', () => {
  it.each([
    ['hi @', { start: 3, query: '' }],
    ['hi @Bo', { start: 3, query: 'bo' }],
    ['@bob/lap', { start: 0, query: 'bob/lap' }],
    ['mail@bob', null],
    ['@bob ', null],
  ])('%s', (text, want) => expect(mentionAt(text, text.length)).toEqual(want))
})

describe('suggest', () => {
  const member = (handle: string, name: string) => ({ handle, name }) as RoomMember
  const all = [member('ann', 'Ann'), member('bob', 'Bob'), member('bob/laptop', 'Annex'), member('', 'Gone')]
  const handles = (query: string) => suggest(all, query).map((m) => m.handle)

  it('puts the handles first, then the names', () => {
    expect(handles('ann')).toEqual(['ann', 'bob/laptop'])
    expect(handles('bob')).toEqual(['bob', 'bob/laptop'])
  })
  it('has nothing to add to a finished mention', () => expect(handles('bob/laptop')).toEqual([]))
  it('leaves out who has no handle', () => expect(handles('')).toEqual(['ann', 'bob', 'bob/laptop']))
})
