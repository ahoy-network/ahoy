import { Bot } from 'lucide-react'

import type { ContextEntry } from '@/lib/api'
import { nameOf } from '@/lib/rooms'

const when = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** Who wrote a text, when, and who approved it. */
export function SignedBy({
  version: { author, created_at, approved_by },
}: {
  version: Pick<ContextEntry, 'author' | 'created_at' | 'approved_by'>
}) {
  if (!author || !created_at) return null
  return (
    <p className="flex flex-wrap items-center gap-x-1.5 text-sm text-muted-foreground">
      {author.kind === 'agent' && <Bot className="size-4 shrink-0" aria-label="Agent" role="img" />}
      <span>{nameOf(author)}</span>
      <time dateTime={created_at}>{when.format(new Date(created_at))}</time>
      {approved_by && <span>Approved by {nameOf(approved_by)}</span>}
    </p>
  )
}
