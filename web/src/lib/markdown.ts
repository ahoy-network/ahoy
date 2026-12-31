import { toString } from 'mdast-util-to-string'
import type { Nodes, Root } from 'mdast'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfmFromMarkdown } from 'mdast-util-gfm'
import { gfm } from 'micromark-extension-gfm'

/** Nested deeper than this it is no longer something written to be read. */
const DEEPEST = 40

// What would open it that many times. Reading it takes seconds, or the whole stack.
const TOO_DEEP = /^[ \t]*(?:[-+*][ \t]+|\d+[.)][ \t]+|>[ \t]*){40,}[^\s*-]|[*_~]{80}[^\s*_~]|(?:!?\[){80}/m

// HTML is text like any other. The rest would make something written disappear,
// or turn into what its author did not mean: a line over dashes into a title, an
// indented one into code.
const OFF = [
  'htmlFlow',
  'htmlText',
  'characterReference',
  'setextUnderline',
  'codeIndented',
  'definition',
  'gfmFootnoteCall',
  'gfmFootnoteDefinition',
  'gfmPotentialFootnoteCall',
]

// Pairing the marks of bold and such takes the square of how many there are.
const MANY = 500
const NO_MARKS = { disable: { null: ['attention', 'strikethrough'] } }

const syntax = [gfm({ singleTilde: false }), { disable: { null: OFF } }]
const tree = [gfmFromMarkdown()]

export interface Parsed {
  root: Root
  /** What the positions of the tree refer to. */
  source: string
  /** Where a position of the tree is in the text as it was written. */
  at: (offset: number) => number
}

/** Reads a text as Markdown. Nothing when it only makes sense as it was written. */
export function parse(text: string): Parsed | undefined {
  if (TOO_DEEP.test(text)) return undefined
  const { source, added } = separate(text)
  const at = (offset: number) => offset - countBefore(added, offset)
  try {
    const extensions = tooManyMarks(source) ? [...syntax, NO_MARKS] : syntax
    const root = fromMarkdown(source, { extensions, mdastExtensions: tree })
    return shows(root) ? { root, source, at } : undefined
  } catch {
    return undefined // it ran out of stack
  }
}

/** How many of some places, in order, come before another. */
function countBefore(places: number[], place: number): number {
  let [low, high] = [0, places.length]
  while (low < high) {
    const middle = (low + high) >> 1
    if (places[middle]! < place) low = middle + 1
    else high = middle
  }
  return low
}

function tooManyMarks(text: string): boolean {
  return text.split(/\n[ \t]*\n/).some((part) => (part.match(/[*_~]+/g)?.length ?? 0) > MANY)
}

/** What it says in one line, without its marks. */
export function plain(text: string): string {
  const root = parse(text)?.root
  return (root ? root.children.map((n) => toString(n)).join(' ') : text).replace(/\s+/g, ' ').trim()
}

/** Whether a text looks different once it is read as Markdown. */
export function isFormatted(text: string): boolean {
  const blocks = parse(text)?.root.children ?? []
  return blocks.some((b) => b.type !== 'paragraph' || b.children.some((c) => c.type !== 'text' && c.type !== 'break'))
}

/** Whether it is not too deep, and has something to see: a lone "#" is an empty title. */
function shows(root: Root): boolean {
  let some = false
  const left: [Nodes, number][] = [[root, 0]]
  for (let next = left.pop(); next; next = left.pop()) {
    const [node, depth] = next
    if (depth > DEEPEST) return false
    if ('children' in node) for (const child of node.children) left.push([child, depth + 1])
    else some ||= node.type !== 'text' || node.value.trim() !== ''
  }
  return some
}

const OPENS = /^(?:[ \t>]|[-+*][ \t]|\d{1,9}[.)][ \t])*(`{3,}|~{3,})(.*)$/
const CLOSES = /^[ \t>]*(`{3,}|~{3,})[ \t]*$/
const QUOTE = /^ {0,3}>/
const ITEM = /^[ \t]*(?:[-+*]|\d{1,9}[.)])(?:[ \t]|$)/

export interface Fence {
  mark: string
  quoted: boolean
}

/** The block of code that goes on after a line, given the one that was open before it. */
export function fenceAfter(line: string, open?: Fence): Fence | undefined {
  if (open && !(open.quoted && !QUOTE.test(line))) {
    return CLOSES.exec(line)?.[1]?.startsWith(open.mark) ? undefined : open
  }
  const [, mark, rest = ''] = OPENS.exec(line) ?? []
  return mark && !(mark.startsWith('`') && rest.includes('`')) ? { mark, quoted: QUOTE.test(line) } : undefined
}

/**
 * Ends a quote or a list at the first line that is not of it. Markdown would
 * take that line for a part of the last one, and an answer written right under
 * a quote would read as words of the other person. Says where it added a line.
 */
function separate(text: string): { source: string; added: number[] } {
  const out: string[] = []
  const added: number[] = []
  let length = 0
  let fence: Fence | undefined
  let open: 'quote' | 'list' | undefined
  for (const line of text.replace(/\r\n?/g, '\n').split('\n')) {
    const quote = QUOTE.test(line)
    const inside = fence && (quote || !fence.quoted)
    fence = fenceAfter(line, fence)
    if (!inside && line.trim()) {
      const item = ITEM.test(line)
      const goesOn = open === 'quote' ? quote : !quote && (item || /^[ \t]/.test(line))
      if (open && !goesOn) {
        out.push('')
        added.push(length++)
      }
      if (quote) open = 'quote'
      else if (item) open = 'list'
      else if (!goesOn) open = undefined
    } else if (!inside && open === 'quote') open = undefined
    out.push(line)
    length += line.length + 1
  }
  return { source: out.join('\n'), added }
}

/** The address of a link that may be followed: to a site or an email, never to run something. */
export function addressOf(url: string): string | undefined {
  return /^(?:https?:\/\/|mailto:)/i.test(url) ? url : undefined
}

// They change the order in which the letters around them are read.
const REORDERS = /[\u202a-\u202e\u2066-\u2069]/

const SITE = /(?:^|:\/\/|[^\p{L}\p{N}./_-])((?:[\p{L}\p{N}-]+\.)+\p{L}{2,})(?![\p{L}\p{N}-])/gu

/** The site of an address, or of an email. */
export function siteOf(url: string): string {
  try {
    const { protocol, hostname, pathname } = new URL(url)
    if (protocol === 'mailto:') return decodeURIComponent(pathname).split('@').at(-1)!.toLowerCase()
    return hostname.replace(/^www\.|\.$/g, '')
  } catch {
    return ''
  }
}

/** Whether what a link says may be taken for another site than the one it goes to. */
export function misleads(label: string, url: string): boolean {
  const site = siteOf(url)
  if (!site || REORDERS.test(label)) return true
  // https://bank.test@evil.test, and letters of other alphabets that look the same.
  const [, host = ''] = /^https?:\/\/([^/?#]*)/i.exec(url) ?? []
  if (host.includes('@') || /(?!\p{Script=Latin})\p{L}/u.test(host)) return true
  const said = label.replace(/\p{Cf}/gu, '')
  return [...said.matchAll(SITE)].some(([, name]) => siteOf(`http://${name}`) !== site)
}
