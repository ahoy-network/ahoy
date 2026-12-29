import { useId, type ReactNode } from 'react'

/** A part of a settings page: what it is about, what can be done, and what it holds. */
export function Section({
  title,
  count,
  about,
  actions,
  children,
}: {
  title: string
  /** How many there are of what it lists. */
  count?: number
  about?: ReactNode
  /** What goes on the right of its title. */
  actions?: ReactNode
  children: ReactNode
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="space-y-3">
      <div className="flex items-center justify-between gap-4">
        <div className="min-w-0 space-y-0.5">
          <h2 className="font-semibold">
            <span id={id}>{title}</span>{' '}
            {count !== undefined && <span className="font-normal text-muted-foreground tabular-nums">{count}</span>}
          </h2>
          {about && <p className="text-[13px] text-muted-foreground">{about}</p>}
        </div>
        {actions && <div className="-my-1 flex shrink-0 gap-2">{actions}</div>}
      </div>
      {children}
    </section>
  )
}
