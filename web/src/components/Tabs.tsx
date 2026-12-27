import type { ReactNode } from 'react'
import { NavLink } from 'react-router-dom'

import { cn } from '@/lib/utils'

export interface Tab {
  to: string
  label: ReactNode
}

/** The views of one conversation, each at its own address. The first one is the conversation itself. */
export function Tabs({ label, tabs }: { label: string; tabs: Tab[] }) {
  return (
    <nav aria-label={label} className="flex shrink-0 gap-0.5 rounded-[10px] bg-hover p-[3px] max-md:order-last max-md:w-full">
      {tabs.map((t, i) => (
        <NavLink
          key={t.to}
          to={t.to}
          end={i === 0}
          className={({ isActive }) =>
            cn(
              'inline-flex h-7 items-center gap-1.5 rounded-[7px] px-3 text-[13px] max-md:h-8 max-md:flex-1 max-md:justify-center font-medium text-muted-foreground hover:text-foreground',
              isActive && 'bg-background text-foreground shadow-[0_1px_2px_oklch(.2_.02_262/.12)]',
            )
          }
        >
          {t.label}
        </NavLink>
      ))}
    </nav>
  )
}
