import { diffLines, fold, type Gap, type Line } from '@/lib/diff'

const MARK = { same: ' ', added: '+', removed: '-' }
const show = (lines: (Line | Gap)[]) => lines.map((l) => (l.kind === 'gap' ? `~${l.lines}` : MARK[l.kind] + l.text))
const text = (lines: Line[], without: Line['kind']) =>
  lines
    .filter((l) => l.kind !== without)
    .map((l) => l.text)
    .join('\n')

describe('diffLines', () => {
  it.each([
    ['nothing', '', '', []],
    ['the same', 'a\nb', 'a\nb', [' a', ' b']],
    ['a first text', '', 'a\nb', ['+a', '+b']],
    ['emptied', 'a', '', ['-a']],
    ['a line in the middle', 'a\nb\nc', 'a\nx\nc', [' a', '-b', '+x', ' c']],
    ['a line repeated', 'a\na', 'a\na\na', [' a', ' a', '+a']],
    ['moved', 'a\nb\nc', 'c\na\nb', ['+c', ' a', ' b', '-c']],
  ])('%s', (_, from, to, want) => {
    expect(show(diffLines(from, to))).toEqual(want)
  })

  it('always leads from one text to the other, however long', () => {
    const numbered = (every: number) =>
      Array.from({ length: 5_000 }, (_, i) => (i % every === 0 ? `changed ${every}` : `line ${i}`)).join('\n')
    for (const [from, to] of [[numbered(7), numbered(5)], ['b\na\nc\na', 'a\nb\na\nd']] as const) {
      const lines = diffLines(from, to)
      expect(text(lines, 'added')).toBe(from)
      expect(text(lines, 'removed')).toBe(to)
    }
  })
})

describe('fold', () => {
  it('keeps the changes and what surrounds them', () => {
    const from = 'a\nb\nc\nd\ne\nf\ng'
    expect(show(fold(diffLines(from, from.replace('d', 'x')), 1))).toEqual(['~2', ' c', '-d', '+x', ' e', '~2'])
    expect(show(fold(diffLines(from, from)))).toEqual(['~7'])
  })
})
