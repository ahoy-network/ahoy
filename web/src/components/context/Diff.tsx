import { useMemo } from 'react'

import { diffLines, fold } from '@/lib/diff'

/** What changes from one text to another. */
export function Diff({ label, from, to }: { label: string; from: string; to: string }) {
  const lines = useMemo(() => fold(diffLines(from, to)), [from, to])
  if (from === to) return <p className="text-sm text-muted-foreground">Both say the same.</p>
  return (
    <ol
      aria-label={label}
      className="max-h-96 overflow-y-auto rounded-md border py-1 font-mono text-xs break-words whitespace-pre-wrap"
    >
      {lines.map((line, i) => {
        if (line.kind === 'gap') {
          return (
            <li key={i} className="px-3 py-1 text-muted-foreground">
              {line.lines} unchanged {line.lines === 1 ? 'line' : 'lines'}
            </li>
          )
        }
        const Tag = { added: 'ins' as const, removed: 'del' as const, same: 'span' as const }[line.kind]
        const look = { added: 'bg-emerald-500/15', removed: 'bg-red-500/15', same: '' }[line.kind]
        return (
          <li key={i} className={`flex px-3 ${look}`}>
            <span aria-hidden className="w-4 shrink-0 select-none">
              {{ added: '+', removed: '−', same: '' }[line.kind]}
            </span>
            <Tag className="min-h-4 min-w-0 flex-1 no-underline">{line.text}</Tag>
          </li>
        )
      })}
    </ol>
  )
}
