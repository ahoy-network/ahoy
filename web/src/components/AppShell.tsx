import { useCallback, useEffect, useState } from 'react'
import { Outlet, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { BottomBar } from '@/components/BottomBar'
import { CommandPalette } from '@/components/CommandPalette'
import { Hello } from '@/components/Hello'
import { OfferNotices } from '@/components/OfferNotices'
import { PicturesProvider } from '@/components/PicturesProvider'
import { ServerRail } from '@/components/ServerRail'
import { Sidebar } from '@/components/Sidebar'
import { useEdge } from '@/lib/back'
import { useBadge } from '@/lib/badge'
import { useNarrow } from '@/lib/media'
import { PANELS, TOP } from '@/lib/motion'
import { isPaletteKey, PaletteContext } from '@/lib/palette'
import { Permission } from '@/lib/permissions'
import { usePushHere } from '@/lib/push'
import { useStrip } from '@/lib/strip'
import { cn } from '@/lib/utils'
import { useLive } from '@/live/context'

// Where someone lands, and so where a server greets them.
const START = '/chats'

export function AppShell() {
  const { lost } = useLive()
  const narrow = useNarrow()
  const { pathname, search: params } = useLocation()
  useEdge(useAuth().can(Permission.RoomRead) && narrow)
  usePushHere()
  useBadge()
  const beside = PANELS.some((p) => new URLSearchParams(params).has(p))
  // A panel with the whole page: with the list, on a small screen it would be no larger than beside the conversation.
  const whole = /^\/rooms\/[^/]+\/panels\//.test(pathname)
  // Beside the page it takes nothing from it, so there it is always in sight.
  const strip = useStrip()
  const side = narrow ? strip : undefined
  const bar = narrow && !side && TOP.includes(pathname)
  const [searching, setSearching] = useState(false)
  const search = useCallback(() => setSearching(true), [])
  const done = useCallback(() => setSearching(false), [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!isPaletteKey(e)) return
      e.preventDefault()
      setSearching((now) => !now)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  return (
    <PaletteContext.Provider value={search}>
      <PicturesProvider>
      <div
        data-shell={pathname === '/chats' ? 'list' : 'page'}
        className={cn(
          // Away from the clock, the corners, the keyboard and the line at the bottom of a phone.
          'relative flex h-[var(--seen,100dvh)] pt-(--above) pr-[env(safe-area-inset-right)] pl-[env(safe-area-inset-left)]',
          narrow && pathname !== '/chats' ? 'bg-background' : 'bg-sidebar',
          // The page has 8px of its own under it.
          !narrow && 'pb-[max(0px,calc(var(--below)-8px))]',
        )}
      >
        {!narrow && (
          // It gives its place to what is open beside a conversation, and keeps its own.
          <div className={cn('contents', beside && 'split:hidden', whole && 'pointer-coarse:max-lg:hidden')}>
            <ServerRail />
            <Sidebar />
          </div>
        )}
        <main
          className={cn(
            'relative flex min-w-0 flex-1 flex-col [--ring:var(--bg-main)]',
            // The bar floats: what scrolls under it leaves this at its end. The keyboard covers it.
            bar && '[--bar:calc(var(--bar-tall)+var(--bar-from)+10px)] in-data-keyboard:[--bar:0px]',
            narrow && pathname === '/chats' ? 'bg-sidebar' : 'bg-background',
            !narrow && 'my-2 mr-2 overflow-hidden rounded-lg border',
            beside && 'split:ml-2',
            !narrow && whole && 'pointer-coarse:max-lg:ml-2',
            narrow && !bar && 'pb-(--below)',
          )}
        >
          {lost && (
            <p role="status" className="border-b bg-attention-soft px-4 py-2 text-sm text-attention">
              Connection lost. Reconnecting…
            </p>
          )}
          {/* The list of chats scrolls by itself, under whatever is over it. */}
          <div className={cn('min-h-0 flex-1 overflow-y-auto', narrow && pathname === '/chats' && 'flex flex-col')}>
            {pathname === START && <OfferNotices />}
            {pathname === START && <Hello />}
            <Outlet />
          </div>
          {bar && <BottomBar />}
        </main>
        {side && <BottomBar side={side} />}
      </div>
      {searching && <CommandPalette onClose={done} />}
      </PicturesProvider>
    </PaletteContext.Provider>
  )
}
