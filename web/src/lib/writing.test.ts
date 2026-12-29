import { breakLine, format, inCode, pasteOver, type Box, type Edit, type Format } from '@/lib/writing'

/** "a [b] c" is a box with b selected; "a | c" has the caret there. */
function box(text: string): Box {
  if (text.includes('|')) {
    const at = text.indexOf('|')
    return { text: text.replace('|', ''), start: at, end: at }
  }
  const start = text.indexOf('«')
  return { text: text.replace(/[«»]/g, ''), start, end: text.indexOf('»') - 1 }
}

function after({ text }: Box, edit?: Edit): string | undefined {
  if (!edit) return undefined
  const all = text.slice(0, edit.from) + edit.insert + text.slice(edit.to)
  const [a, b] = edit.select
  return a === b ? `${all.slice(0, a)}|${all.slice(a)}` : `${all.slice(0, a)}«${all.slice(a, b)}»${all.slice(b)}`
}

describe('format', () => {
  it.each<[Format, string, string]>([
    ['bold', 'a «b» c', 'a **«b»** c'],
    ['bold', 'a **«b»** c', 'a «b» c'],
    ['bold', 'a «**b**» c', 'a «b» c'],
    ['bold', 'a« b »c', 'a **«b»** c'],
    ['italic', 'a |', 'a _|_'],
    ['bold', '**a|**', '**a**|'],
    ['bold', 'a |**b**', 'a **|****b**'],
    ['italic', 'a«b»c', 'a*«b»*c'],
    ['italic', 'a*«b»*c', 'a«b»c'],
    ['code', '«a`b»', '``«a`b»``'],
    ['code', '«a\nb»', '```\n«a\nb»\n```'],
    ['block', 'say |', 'say \n```\n|\n```'],
    ['link', 'see «docs»', 'see [docs](|)'],
    ['link', 'see |', 'see [|]()'],
    ['list', '«a\nb»', '«- a\n- b»'],
    ['list', '«- a\n- b»', '«a\nb»'],
    ['numbers', '«- a\n- b»', '«1. a\n2. b»'],
    ['quote', '«> a\n\n> b»', '«a\n\nb»'],
    ['numbers', '«a\n\nb»', '«1. a\n\n2. b»'],
    ['quote', 'one\ntw|o', 'one\n> tw|o'],
    ['quote', '|\nabc', '> |\nabc'],
    ['list', '|\nabc', '- |\nabc'],
  ])('%s: %j', (as, from, want) => expect(after(box(from), format(box(from), as))).toBe(want))
})

describe('breakLine', () => {
  it.each([
    ['- a|', '- a\n- |'],
    ['9. a|', '9. a\n10. |'],
    ['  * a|', '  * a\n  * |'],
    ['- [x] a|', '- [x] a\n- [ ] |'],
    ['> a|', '> a\n> |'],
    ['- a\n- |', '- a\n|'],
    ['```\n  a|', '```\n  a\n  |'],
    ['plain|', undefined],
  ])('%j', (from, want) => expect(after(box(from), breakLine(box(from)))).toBe(want))
})

describe('inCode', () => {
  it.each([
    ['```js\na', true],
    ['```js\na\n```', false],
    ['````\n```\n', true],
    ['```a``` b', false],
    ['> ```\n> a', true],
    ['> ```\n> a\nb', false],
  ])('%j is %s', (text, want) => expect(inCode(text, text.length)).toBe(want))
})

describe('pasteOver', () => {
  it.each([
    ['see «docs»', 'https://a.test/x', 'see [docs](https://a.test/x)|'],
    ['see |', 'https://a.test', undefined],
    ['«docs»', 'not an address', undefined],
    ['«https://a.test»', 'https://b.test', undefined],
    ['```\n«docs»', 'https://a.test', undefined],
  ])('%j with %s', (from, url, want) => expect(after(box(from), pasteOver(box(from), url))).toBe(want))
})
