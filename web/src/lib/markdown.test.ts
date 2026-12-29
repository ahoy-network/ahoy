import { isFormatted, misleads, parse } from '@/lib/markdown'

const N = 16_000 // the longest message

describe('parse', () => {
  it.each([
    ['quotes', '>'.repeat(N)],
    ['quotes with spaces', '> '.repeat(N / 2) + 'a'],
    ['lists', '- '.repeat(4000) + 'a'],
    ['nested lists', Array.from({ length: 120 }, (_, i) => '  '.repeat(i) + '- a').join('\n')],
    ['bold', '**'.repeat(N / 4) + 'a' + '**'.repeat(N / 4)],
    ['bold with spaces', '** '.repeat(N / 3)],
    ['marks', '*a_ '.repeat(N / 4)],
    ['emphasis', '*a_'.repeat(N / 3)],
    ['a long session', '*a_'.repeat(21_000)],
    ['images', '!['.repeat(3000) + 'a' + '](b)'.repeat(2500)],
    ['brackets', '['.repeat(N)],
    ['a table', '|a'.repeat(200) + '\n' + '|-'.repeat(200) + '\n' + '|\n'.repeat(5000)],
  ])('is not held up by %s', (_, text) => {
    const from = performance.now()
    expect(() => parse(text)).not.toThrow()
    expect(performance.now() - from).toBeLessThan(2500)
  })

  it('leaves what is too deep as it was written', () => {
    expect(parse('>'.repeat(200) + 'a')).toBeUndefined()
    expect(parse('**'.repeat(1000) + 'a' + '**'.repeat(1000))).toBeUndefined()
  })
  it.each(['-'.repeat(200), '='.repeat(200), '- - - - - -', '*'.repeat(100)])(
    'takes a line for what it is: %s',
    (text) => expect(parse(text)).toBeDefined(),
  )
})

describe('isFormatted', () => {
  it.each([
    ['plain', false],
    ['two\nlines', false],
    ['two\n\nparagraphs', false],
    ['**bold**', true],
    ['- item', true],
    ['https://a.test', true],
  ])('%j is %s', (text, want) => expect(isFormatted(text)).toBe(want))
})

describe('misleads', () => {
  it.each([
    ['https://bank.test', 'https://evil.test', true],
    ['bank.test/login', 'https://bank.test.evil.test/login', true],
    ['www.bank.test', 'https://bank.test/a', false],
    ['the docs', 'https://evil.test', false],
    ['\u200bbank.test', 'https://evil.test', true],
    ['go to (bank.test).', 'https://evil.test', true],
    ['help@bank.test', 'https://evil.test', true],
    ['help@bank.test', 'mailto:help@bank.test', false],
    ['help@bank.test', 'mailto:me@evil.test', true],
    ['docs\u202e', 'https://evil.test', true],
    ['https://bank.test@evil.test', 'https://bank.test@evil.test', true],
    ['https://b\u0430nk.test', 'https://b\u0430nk.test', true],
    ['https://espa\u00f1a.test', 'https://espa\u00f1a.test', false],
    ['https://a.test/x/file.name.md', 'https://a.test/x/file.name.md', false],
    ['bank.test', 'https://bank.test./', false],
    ['v1.2', 'https://a.test', false],
  ])('%s to %s: %s', (label, url, want) => expect(misleads(label, url)).toBe(want))
})
