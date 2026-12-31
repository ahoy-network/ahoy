import { useEffect, useRef, type ReactNode } from 'react'
import { NavLink, useLocation } from 'react-router-dom'

import { useGoBack } from '@/lib/back'
import { useNarrow } from '@/lib/media'
import { cn } from '@/lib/utils'

export interface Tab {
  to: string
  label: ReactNode
}

/**
 * The views of one conversation, each at its own address. The first one is the conversation itself. On a phone they are
 * one screen, which the way back leaves whatever view is open; elsewhere the browser goes back through them.
 */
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
        <View key={t.to} tab={t} end={i === 0} />
      ))}
    </nav>
  )
}

function View({ tab, end }: { tab: Tab; end: boolean }) {
  const narrow = useNarrow()
  const goBack = useGoBack(tab.to)
  return (
    <NavLink
      to={tab.to}
      end={end}
      replace={narrow}
      onClick={narrow ? goBack : undefined}
      className={({ isActive }) =>
        cn(
          'inline-flex h-[34px] shrink-0 items-center gap-1.5 border-b-2 border-transparent text-[13px] font-medium text-muted-foreground hover:text-foreground finger:h-[42px]',
          isActive && 'border-foreground text-foreground',
        )
      }
    >
      {tab.label}
    </NavLink>
  )
}
