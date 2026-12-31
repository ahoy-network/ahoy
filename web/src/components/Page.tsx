import type { ReactNode } from 'react'

/** A page that is not a conversation: its name on top, as a conversation has, and what it holds. */
export function Page({
  title,
  about,
  tabs,
  actions,
  wide,
  back,
  children,
}: {
  title: string
  about?: ReactNode
  tabs?: ReactNode
  /** What goes on the right of its name. */
  actions?: ReactNode
  /** Takes the whole width, with no margins of its own. */
  wide?: boolean
  /** Before its name, where it is a screen over another. */
  back?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="flex h-full flex-col">
      <header className="shrink-0 border-b">
        <div className="flex h-12 items-center gap-3 px-5 finger:h-14 short:h-11">
          {back}
          <div className="flex min-w-0 flex-1 items-baseline gap-2.5">
            <h1 className="shrink-0 font-semibold finger:text-2xl finger:font-bold short:text-lg">{title}</h1>
            {about && <p className="min-w-0 truncate text-[13px] text-muted-foreground">{about}</p>}
          </div>
          {actions}
        </div>
        {tabs && <div className="-mb-px px-5">{tabs}</div>}
      </header>
      <div className="min-h-0 flex-1 scroll-pb-(--bar) overflow-y-auto pb-(--bar)">
        {wide ? children : <div className="mx-auto w-full max-w-[760px] px-5 pt-6 pb-12">{children}</div>}
      </div>
    </div>
  )
}
