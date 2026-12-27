import type { Mention, RoomMember } from '@/lib/api'

const SUGGESTIONS = 8

// What may come before the @ of a mention, as the server reads it: neither an
// email nor a path is one.
const BEFORE = String.raw`(^|[^a-z0-9_@/.-])`
const HANDLE = String.raw`[a-z0-9](?:[a-z0-9-]*[a-z0-9])?`
const TOKENS = new RegExp(String.raw`(https?://[^\s<>]+)|${BEFORE}@(${HANDLE}(?:/${HANDLE})?)`, 'gi')
const TYPING = new RegExp(String.raw`${BEFORE}@([a-z0-9-]*(?:/[a-z0-9-]*)?)$`, 'i')

export interface Piece {
  kind: 'text' | 'link' | 'mention'
  text: string
  /** Of a mention: who it calls. */
  mention?: Mention
}

/** Splits a body into plain text, links and the mentions the server found. */
export function piecesOf(body: string, mentions: Mention[]): Piece[] {
  const out: Piece[] = []
  let done = 0
  const push = (kind: Piece['kind'], start: number, end: number, mention?: Mention) => {
    if (start > done) out.push({ kind: 'text', text: body.slice(done, start) })
    out.push({ kind, text: body.slice(start, end), mention })
    done = end
  }
  for (const match of body.matchAll(TOKENS)) {
    const [whole, url, before = '', handle = ''] = match
    if (url) {
      push('link', match.index, match.index + withoutPunctuation(url).length)
      continue
    }
    const mention = mentions.find((m) => m.handle === handle.toLowerCase())
    if (mention) push('mention', match.index + before.length, match.index + whole.length, mention)
  }
  if (done < body.length) out.push({ kind: 'text', text: body.slice(done) })
  return out
}

/** A link at the end of a sentence does not include its full stop. */
function withoutPunctuation(url: string): string {
  return url.replace(url.includes('(') ? /[.,;:!?'"\]]+$/ : /[.,;:!?'")\]]+$/, '')
}

/** The mention being typed right before the caret. */
export function mentionAt(text: string, caret: number): { start: number; query: string } | null {
  const query = TYPING.exec(text.slice(0, caret))?.[2]
  return query === undefined ? null : { start: caret - query.length - 1, query: query.toLowerCase() }
}

/** The members a mention being typed may be calling, the closest first. */
export function suggest(members: RoomMember[], query: string): RoomMember[] {
  const starts = members.filter((m) => m.handle.startsWith(query))
  const named = members.filter((m) => m.handle && !starts.includes(m) && m.name.toLowerCase().includes(query))
  const found = [...starts.filter((m) => m.handle), ...named].slice(0, SUGGESTIONS)
  return found.length === 1 && found[0]?.handle === query ? [] : found
}
