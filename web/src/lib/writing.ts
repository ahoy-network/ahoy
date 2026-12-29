import type { ClipboardEvent, KeyboardEvent } from 'react'

import { fenceAfter, type Fence } from '@/lib/markdown'
import { isTouch } from '@/lib/media'

/** A text box: what it has, and what is selected. */
export interface Box {
  text: string
  start: number
  end: number
}

/** Puts `insert` in place of a stretch, and then selects another. */
export interface Edit {
  from: number
  to: number
  insert: string
  select: [number, number]
}

export type Format = 'bold' | 'italic' | 'strike' | 'code' | 'block' | 'link' | 'list' | 'numbers' | 'quote'

const MARKS = { bold: '**', italic: '_', strike: '~~', code: '`' }

/** Gives a format to what is selected, or takes it away when it has it. */
export function format(box: Box, as: Format): Edit {
  switch (as) {
    case 'list':
    case 'numbers':
    case 'quote':
      return prefix(box, as)
    case 'link':
      return link(box, '')
    case 'block':
      return block(box)
    case 'code':
      if (box.text.slice(box.start, box.end).includes('\n')) return block(box)
      return wrap(box, box.text.slice(box.start, box.end).includes('`') ? '``' : MARKS.code)
    case 'italic':
      return wrap(box, inWord(box) ? '*' : MARKS.italic)
    default:
      return wrap(box, MARKS[as])
  }
}

/** Whether what is selected is a part of a word, where Markdown takes no "_". */
function inWord({ text, start, end }: Box): boolean {
  return (
    (/[\p{L}\p{N}]\*?$/u.test(text.slice(0, start)) && start !== end) ||
    (start !== end && /^\*?[\p{L}\p{N}]/u.test(text.slice(end)))
  )
}

function wrap({ text, start, end }: Box, mark: string): Edit {
  // Markdown takes no mark with a space inside of it.
  const chosen = text.slice(start, end)
  if (chosen.trim()) {
    start += chosen.length - chosen.trimStart().length
    end -= chosen.length - chosen.trimEnd().length
  }
  const inside = text.slice(start, end)
  const n = mark.length
  if (text.slice(0, start).endsWith(mark) && text.slice(end).startsWith(mark)) {
    return { from: start - n, to: end + n, insert: inside, select: [start - n, end - n] }
  }
  // Writing inside of the marks, the same keys go out of them.
  const line = text.slice(text.lastIndexOf('\n', start - 1) + 1, start)
  if (!inside && text.slice(end).startsWith(mark) && line.split(mark).length % 2 === 0) {
    return { from: end, to: end, insert: '', select: [end + n, end + n] }
  }
  if (inside.length > 2 * n && inside.startsWith(mark) && inside.endsWith(mark)) {
    return { from: start, to: end, insert: inside.slice(n, -n), select: [start, end - 2 * n] }
  }
  return { from: start, to: end, insert: mark + inside + mark, select: [start + n, end + n] }
}

function block({ text, start, end }: Box): Edit {
  const before = start > 0 && text[start - 1] !== '\n' ? '\n' : ''
  const after = end < text.length && text[end] !== '\n' ? '\n' : ''
  const inside = text.slice(start, end)
  const at = start + before.length + 4
  return {
    from: start,
    to: end,
    insert: `${before}\`\`\`\n${inside}\n\`\`\`${after}`,
    select: [at, at + inside.length],
  }
}

function link({ text, start, end }: Box, url: string): Edit {
  const label = text.slice(start, end)
  const at = start + label.length + 3
  const insert = `[${label}](${url})`
  if (url) return { from: start, to: end, insert, select: [start + insert.length, start + insert.length] }
  return { from: start, to: end, insert, select: label ? [at, at] : [start + 1, start + 1] }
}

const HAS = { list: /^(\s*)[-+*] /, numbers: /^(\s*)\d+[.)] /, quote: /^(\s*)> ?/ }
const ANY = /^(\s*)(?:[-+*] |\d+[.)] )/

function prefix({ text, start, end }: Box, as: 'list' | 'numbers' | 'quote'): Edit {
  const from = text.lastIndexOf('\n', start - 1) + 1
  const next = text.indexOf('\n', end)
  const to = next < 0 ? text.length : next
  const lines = text.slice(from, to).split('\n')
  const written = lines.filter((l) => l.trim())
  const all = written.length > 0 && written.every((l) => HAS[as].test(l))
  let n = 0
  const insert = lines
    .map((line) => {
      if (all) return line.replace(HAS[as], '$1')
      if (as === 'quote') return `> ${line}`
      if (!line.trim() && written.length > 0) return line
      const [, indent = ''] = /^(\s*)/.exec(line)!
      return `${indent}${as === 'list' ? '-' : `${++n}.`} ${line.replace(ANY, '$1').trimStart()}`
    })
    .join('\n')
  const last = from + insert.length
  return { from, to, insert, select: start === end ? [last - (to - end), last - (to - end)] : [from, last] }
}

/** Whether a place is in a block of code, where Enter breaks the line. */
export function inCode(text: string, at: number): boolean {
  let fence: Fence | undefined
  for (const line of text.slice(0, at).split('\n')) fence = fenceAfter(line, fence)
  return !!fence
}

const GOES_ON = /^([ \t]*)(?:([-+*])|(\d{1,8})([.)])|(>))[ \t]+(\[[ xX]\][ \t]+)?/

/** Breaks the line in a list or a quote, which goes on. An empty item ends it. */
export function breakLine({ text, start, end }: Box): Edit | undefined {
  if (inCode(text, start)) {
    const indent = /^[ \t>]*/.exec(text.slice(text.lastIndexOf('\n', start - 1) + 1, start))![0]
    const at = start + 1 + indent.length
    return { from: start, to: end, insert: `\n${indent}`, select: [at, at] }
  }
  const from = text.lastIndexOf('\n', start - 1) + 1
  const found = GOES_ON.exec(text.slice(from, start))
  if (!found) return undefined
  const [mark, indent = '', bullet, number, dot = '', quote, task] = found
  const line = text.slice(from).split('\n', 1)[0]!
  if (line.length === mark.length) return { from, to: start, insert: '', select: [from, from] }
  const insert = `\n${indent}${bullet ?? quote ?? `${Number(number) + 1}${dot}`} ${task ? '[ ] ' : ''}`
  return { from: start, to: end, insert, select: [start + insert.length, start + insert.length] }
}

/** What an address pasted over a text makes of it. */
export function pasteOver({ text, start, end }: Box, pasted: string): Edit | undefined {
  const url = pasted.trim()
  const label = text.slice(start, end)
  if (!/^https?:\/\/[^\s<>()]+$/i.test(url) || !label.trim() || /[\n[\]]/.test(label) || /^https?:\/\//i.test(label))
    return undefined
  if (inCode(text, start)) return undefined
  return link({ text, start, end }, url)
}

export const boxOf = (el: HTMLTextAreaElement): Box => ({
  text: el.value,
  start: el.selectionStart,
  end: el.selectionEnd,
})

/** Changes a text box as if it had been typed, so that undoing works and React hears of it. */
export function apply(el: HTMLTextAreaElement, { from, to, insert, select }: Edit) {
  el.focus()
  el.setSelectionRange(from, to)
  // Deprecated, and still the only way that the browser can undo.
  const typed = insert
    ? document.execCommand?.('insertText', false, insert)
    : from === to || document.execCommand?.('delete')
  if (!typed) {
    el.setRangeText(insert)
    el.dispatchEvent(new Event('input', { bubbles: true }))
  }
  el.setSelectionRange(...select)
}

const mac = () => /Mac|iPhone|iPad/.test(navigator.platform)

/** The keys of each format, by where they are: with Shift a number is another character. */
const KEYS: Record<Format, { code: string; shift?: boolean }> = {
  bold: { code: 'KeyB' },
  italic: { code: 'KeyI' },
  strike: { code: 'KeyX', shift: true },
  code: { code: 'KeyE' },
  block: { code: 'KeyE', shift: true },
  link: { code: 'KeyU', shift: true },
  numbers: { code: 'Digit7', shift: true },
  list: { code: 'Digit8', shift: true },
  quote: { code: 'Digit9', shift: true },
}

/** How the keys of a format are written on this computer. */
export function keysOf(as: Format): string {
  const { code, shift } = KEYS[as]
  const key = code.slice(-1)
  return mac() ? `${shift ? '⇧' : ''}⌘${key}` : `Ctrl+${shift ? 'Shift+' : ''}${key}`
}

/** Letters move with the keyboard's layout and numbers do not. */
function pressed(e: KeyboardEvent, code: string): boolean {
  return code.startsWith('Key') ? e.key.toLowerCase() === code.slice(3).toLowerCase() : e.code === code
}

/** Does what a key does to a text in Markdown. Says whether it did something. */
export function onFormatKey(e: KeyboardEvent<HTMLTextAreaElement>): boolean {
  if ((mac() ? e.metaKey : e.ctrlKey) && !e.altKey) {
    const as = (Object.keys(KEYS) as Format[]).find((f) => pressed(e, KEYS[f].code) && !!KEYS[f].shift === e.shiftKey)
    if (!as) return false
    e.preventDefault()
    apply(e.currentTarget, format(boxOf(e.currentTarget), as))
    return true
  }
  return false
}

/** Breaks the line, in a list or in code as each does. */
export function onBreakKey(e: KeyboardEvent<HTMLTextAreaElement>) {
  const edit = breakLine(boxOf(e.currentTarget))
  if (!edit) return
  e.preventDefault()
  apply(e.currentTarget, edit)
}

/** Whether Enter sends, or breaks the line: in code, and where the keyboard has no other way to. */
export function sends(e: KeyboardEvent<HTMLTextAreaElement>): boolean {
  if (e.key !== 'Enter') return false
  if (e.metaKey || e.ctrlKey) return true
  if (e.shiftKey || isTouch()) return false
  return !inCode(e.currentTarget.value, e.currentTarget.selectionStart)
}

/** An address pasted over a text makes it a link. Says whether it did. */
export function onPasteLink(e: ClipboardEvent<HTMLTextAreaElement>): boolean {
  const edit = pasteOver(boxOf(e.currentTarget), e.clipboardData.getData('text/plain'))
  if (!edit) return false
  e.preventDefault()
  apply(e.currentTarget, edit)
  return true
}

/** Whether a key is of what someone composes, such as an accent or Japanese. Safari says so only in the code. */
export const composes = (e: KeyboardEvent) => e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229
