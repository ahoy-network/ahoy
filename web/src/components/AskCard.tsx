import type { ReactNode } from 'react'

import { Brief } from '@/components/Brief'

/** Something that waits for the caller's decision: who asks for what, and what one needs to decide. */
export function AskCard({ label, face, title, at, children }: { label: string; face: ReactNode; title: ReactNode; at?: string; children?: ReactNode }) {
  return (
    <article aria-label={label} className="flex w-full min-w-0 gap-2.5">
      <span className="shrink-0">{face}</span>
      <div className="min-w-0 flex-1 space-y-2.5">
        <div className="flex min-h-7 items-center gap-2.5">
          <p className="min-w-0 flex-1 text-sm break-words">{title}</p>
          {at && <Brief at={at} />}
        </div>
        {children}
      </div>
    </article>
  )
}
