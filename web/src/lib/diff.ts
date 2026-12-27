export interface Line {
  kind: 'same' | 'added' | 'removed'
  text: string
}

/** Unchanged lines left out. */
export interface Gap {
  kind: 'gap'
  lines: number
}

const MAX_CELLS = 4_000_000 // beyond it, finding what two texts share takes too long

const linesOf = (text: string) => (text === '' ? [] : text.split('\n'))

/** What turns one text into another, line by line. */
export function diffLines(from: string, to: string): Line[] {
  const a = linesOf(from)
  const b = linesOf(to)
  let start = 0
  while (start < a.length && start < b.length && a[start] === b[start]) start++
  let end = 0
  while (end < a.length - start && end < b.length - start && a[a.length - 1 - end] === b[b.length - 1 - end]) end++

  const same = (text: string): Line => ({ kind: 'same', text })
  return [
    ...a.slice(0, start).map(same),
    ...middle(a.slice(start, a.length - end), b.slice(start, b.length - end)),
    ...a.slice(a.length - end).map(same),
  ]
}

/** By their longest common subsequence; too long, one replaces the other. */
function middle(a: string[], b: string[]): Line[] {
  const width = b.length + 1
  const shared = new Uint32Array(a.length * b.length > MAX_CELLS ? 0 : (a.length + 1) * width)
  if (shared.length > 0) {
    for (let i = a.length - 1; i >= 0; i--) {
      for (let j = b.length - 1; j >= 0; j--) {
        shared[i * width + j] =
          a[i] === b[j]
            ? shared[(i + 1) * width + j + 1]! + 1
            : Math.max(shared[(i + 1) * width + j]!, shared[i * width + j + 1]!)
      }
    }
  }
  const out: Line[] = []
  let i = 0
  let j = 0
  while (shared.length > 0 && i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      out.push({ kind: 'same', text: a[i++]! })
      j++
    } else if (shared[(i + 1) * width + j]! >= shared[i * width + j + 1]!) {
      out.push({ kind: 'removed', text: a[i++]! })
    } else {
      out.push({ kind: 'added', text: b[j++]! })
    }
  }
  while (i < a.length) out.push({ kind: 'removed', text: a[i++]! })
  while (j < b.length) out.push({ kind: 'added', text: b[j++]! })
  return out
}

/** Leaves only the changes, with a few lines around each. */
export function fold(lines: Line[], around = 3): (Line | Gap)[] {
  const kept = new Set<number>()
  lines.forEach((line, i) => {
    if (line.kind === 'same') return
    for (let near = i - around; near <= i + around; near++) kept.add(near)
  })
  const out: (Line | Gap)[] = []
  lines.forEach((line, i) => {
    const last = out.at(-1)
    if (kept.has(i)) out.push(line)
    else if (last?.kind === 'gap') last.lines++
    else out.push({ kind: 'gap', lines: 1 })
  })
  return out
}
