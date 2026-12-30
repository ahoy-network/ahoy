import { looksOf } from '@/lib/looks'
import { parse } from '@/lib/markdown'

const bob = { user_id: 'u-2', handle: 'bob' }

/** What each stretch says and one of the classes it has. */
const seen = (text: string, as: string) =>
  looksOf(text, [bob])
    .filter((l) => !l.line && l.as.split(' ').includes(as))
    .map((l) => text.slice(l.from, l.to))

/** The lines that have a class. */
const lines = (text: string, as: string) =>
  looksOf(text, [bob])
    .filter((l) => l.line && l.as.split(' ').includes(as))
    .map((l) => text.slice(l.from).split('\n', 1)[0])

describe('looksOf', () => {
  it.each<[string, string, string[]]>([
    ['a **b** c', 'font-semibold', ['**b**']],
    ['a **b** c', 'text-faint', ['**', '**']],
    ['a _b_', 'italic', ['_b_']],
    ['~~old~~', 'line-through', ['old']],
    ['a `x` b', 'font-mono', ['`x`']],
    ['a ``x`y``', 'text-faint', ['``', '``']],
    ['[docs](https://a.test)', 'text-link', ['docs']],
    ['[docs](https://a.test)', 'text-faint', ['[', '](https://a.test)']],
    ['see https://a.test.', 'text-link', ['https://a.test']],
    ['# Title', 'text-[17px]', ['# Title']],
    ['- a\n- **b**', 'text-muted-foreground', ['- ', '- ']],
    ['hey @bob and @ann', 'bg-link-soft', ['@bob']],
    ['```\n@bob\n```', 'bg-link-soft', []],
    ['```js\n**a**\n```', 'text-faint', ['```js', '```']],
    ['a **b', 'font-semibold', []],
    // The parser gets a line more after the quote and after the list.
    ['> a\nb **c**', 'font-semibold', ['**c**']],
    ['> a\n- b\nc **d**\n> e\nf _g_', 'italic', ['_g_']],
    ['> a\n- b\nc **d**\n> e\nf _g_', 'font-semibold', ['**d**']],
  ])('%j has %s', (text, as, want) => expect(seen(text, as)).toEqual(want))

  it('marks whole lines', () => {
    expect(lines('a\n> b\n> c\nd', 'border-l-[3px]')).toEqual(['> b', '> c'])
    expect(lines('a\n```\nb\n\nc\n```\nd', 'font-mono')).toEqual(['```', 'b', '', 'c', '```'])
    expect(lines('```\nnot closed', 'font-mono')).toEqual(['```', 'not closed'])
  })

  it('finds places at once in a text with many lists that end', () => {
    const text = '- a\nb\n'.repeat(3000)
    const { at, source } = parse(text)!
    const from = performance.now()
    for (let i = 0; i < 100_000; i++) at(i % source.length)
    expect(performance.now() - from).toBeLessThan(400)
    expect(at(source.length)).toBe(text.length)
  }, 30_000) // reading the text, which is not what it measures, is slow on a busy machine
})
