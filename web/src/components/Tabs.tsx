import { useEffect, useRef, type ReactNode } from 'react'
import { NavLink, useLocation } from 'react-router-dom'

import { cn } from '@/lib/utils'

export interface Tab {
  to: string
  label: ReactNode
}

/** The views of one conversation, each at its own address. The first one is the conversation itself. */
export function Tabs({ label, tabs }: { label: string; tabs: Tab[] }) {
  const nav = useRef<HTMLElement>(null)
  const { pathname } = useLocation()
  // On a phone they may not all fit: the open one is always in sight.
  useEffect(() => {
    nav.current?.querySelector('[aria-current="page"]')?.scrollIntoView?.({ block: 'nearest', inline: 'center' })
  }, [pathname])
  return (
    <nav ref={nav} aria-label={label} className="flex gap-[18px] overflow-x-auto overflow-y-hidden [scrollbar-width:none]">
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
