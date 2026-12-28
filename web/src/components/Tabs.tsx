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
    <nav aria-label={label} className="flex gap-[18px] overflow-x-auto overflow-y-hidden [scrollbar-width:none]">
      {tabs.map((t, i) => (
        <NavLink
          key={t.to}
          to={t.to}
          end={i === 0}
          className={({ isActive }) =>
            cn(
              'inline-flex h-[34px] shrink-0 items-center gap-1.5 border-b-2 border-transparent text-[13px] font-medium text-muted-foreground hover:text-foreground max-md:h-[42px]',
              isActive && 'border-foreground text-foreground',
            )
          }
        >
          {t.label}
        </NavLink>
      ))}
    </nav>
  )
}
