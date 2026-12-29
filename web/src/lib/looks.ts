import type { Nodes } from 'mdast'

import type { Mention } from '@/lib/api'
import { parse } from '@/lib/markdown'
import { piecesOf } from '@/lib/mentions'

/** How a stretch of a text being written looks, or the whole line that starts at `from`. */
export interface Look {
  from: number
  to: number
  as: string
  line?: boolean
}

// As in Markdown.tsx, but for the marks, which are still there.
const MARK = 'text-faint'
const TITLES = ['text-[17px] font-semibold', 'text-[15px] font-semibold', 'font-semibold']
const CODE = 'bg-foreground/6 font-mono text-[13px]'
const INLINE_CODE = 'rounded bg-foreground/6 py-0.5 font-mono text-[0.88em] leading-none'
const QUOTE = 'border-l-[3px] pl-3! text-muted-foreground'
const MENTION = 'rounded bg-link-soft px-0.5 font-medium text-link'

const FENCE = /^[ \t>]*(?:`{3,}|~{3,})[ \t]*$/

/** What a text being written looks like. Nothing in it moves or goes: only its marks fade. */
export function looksOf(text: string, mentions: Mention[]): Look[] {
  const parsed = parse(text)
  const out: Look[] = []
  const blocks: [number, number][] = []
  const add = (from: number, to: number, as: string) => {
    if (from < to) out.push({ from, to, as })
  }
  const lines = (from: number, to: number, as: string) => {
    for (let at = text.lastIndexOf('\n', from - 1) + 1; at <= to;) {
      out.push({ from: at, to: at, as, line: true })
      const next = text.indexOf('\n', at)
      if (next < 0) return
      at = next + 1
    }
  }
  const place = (node: Nodes): [number, number] => [
    parsed!.at(node.position?.start.offset ?? 0),
    parsed!.at(node.position?.end.offset ?? 0),
  ]
  /** Fades what is around the content of a node, and says where the content is. */
  const around = (node: Nodes, from: number, to: number): [number, number] => {
    const children = 'children' in node ? node.children : []
    const [first, last] = [children[0], children.at(-1)]
    if (!first || !last) return [from, from]
    const inside: [number, number] = [place(first)[0], place(last)[1]]
    add(from, inside[0], MARK)
    add(inside[1], to, MARK)
    return inside
  }

  const visit = (node: Nodes) => {
    const [from, to] = place(node)
    switch (node.type) {
      case 'strong':
        add(from, to, 'font-semibold')
        around(node, from, to)
        break
      case 'emphasis':
        add(from, to, 'italic')
        around(node, from, to)
        break
      case 'delete':
        add(...around(node, from, to), 'line-through')
        break
      case 'inlineCode': {
        const marks = /^`+/.exec(text.slice(from, to))?.[0].length ?? 0
        add(from, to, INLINE_CODE)
        add(from, from + marks, MARK)
        add(to - marks, to, MARK)
        break
      }
      case 'link':
        add(...around(node, from, to), 'text-link')
        break
      case 'heading':
        add(from, to, TITLES[Math.min(node.depth, 3) - 1]!)
        around(node, from, to)
        break
      case 'blockquote':
        lines(from, to, QUOTE)
        break
      case 'listItem':
        add(from, node.children[0] ? place(node.children[0])[0] : to, 'text-muted-foreground')
        break
      case 'code': {
        blocks.push([from, to])
        lines(from, to, CODE)
        const first = text.indexOf('\n', from)
        add(from, first < 0 ? to : Math.min(first, to), MARK)
        const last = text.lastIndexOf('\n', to - 1) + 1
        if (last > from && FENCE.test(text.slice(last, to))) add(last, to, MARK)
        break
      }
      case 'table':
        lines(from, to, 'font-mono text-[13px]')
        break
      case 'thematicBreak':
        add(from, to, MARK)
    }
    if ('children' in node) node.children.forEach(visit)
  }
  if (parsed) visit(parsed.root)

  let at = 0
  for (const piece of piecesOf(text, mentions)) {
    const from = at
    at += piece.text.length
    if (piece.kind === 'mention' && !blocks.some(([a, b]) => a <= from && from < b)) add(from, at, MENTION)
  }
  return out
}
