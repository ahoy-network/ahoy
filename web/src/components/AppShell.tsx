import { useCallback, useEffect, useRef, useState } from 'react'
import { Outlet, useLocation, useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { BottomBar, InStrip } from '@/components/BottomBar'
import { CommandPalette } from '@/components/CommandPalette'
import { Hello } from '@/components/Hello'
import { NewMenu } from '@/components/NewMenu'
import { OfferNotices } from '@/components/OfferNotices'
import { PicturesProvider } from '@/components/PicturesProvider'
import { Rest } from '@/components/Rest'
import { ServerRail } from '@/components/ServerRail'
import { Sidebar } from '@/components/Sidebar'
import { YouLink } from '@/components/YouLink'
import { useThemeHere } from '@/lib/appearance'
import { useEdge } from '@/lib/back'
import { useBadge } from '@/lib/badge'
import { useNarrow } from '@/lib/media'
import { barOf, isSection, PANELS, TOP } from '@/lib/motion'
import { isPaletteKey, PaletteContext } from '@/lib/palette'
import { Permission } from '@/lib/permissions'
import { usePushHere } from '@/lib/push'
import { useDocked, useStrip } from '@/lib/strip'
import { cn } from '@/lib/utils'
import { useLive } from '@/live/context'
import { MessagesPage } from '@/pages/MessagesPage'

// Where someone lands, and so where a server greets them.
const START = '/chats'

export function AppShell() {
  const { lost } = useLive()
  const narrow = useNarrow()
  const { key, pathname, search: params } = useLocation()
  const navigate = useNavigate()
  useEdge(useAuth().can(Permission.RoomRead) && narrow)
  usePushHere()
  useThemeHere()
  useBadge()
  const beside = PANELS.some((p) => new URLSearchParams(params).has(p))
  // A panel with the whole page: with the list, on a small screen it would be no larger than beside the conversation.
  const whole = /^\/rooms\/[^/]+\/panels\//.test(pathname)
  // Beside the page it takes nothing from it, so there it is always in sight.
  const strip = useStrip()
  const docked = useDocked()
  const bar = narrow && !strip && TOP.includes(pathname)
  // The section whose list is beside the page. It changes by itself, and what is open stays.
  const [list, setList] = useState({ key, open: barOf(key, pathname) })
  if (list.key !== key) setList({ key, open: narrow || isSection(pathname) ? barOf(key, pathname) : list.open })
  const column = useRef<HTMLDivElement>(null)
  const openList = (open: string) => {
    setList({ key, open })
    // What is beside the conversation has the place of the list.
    if (column.current && !column.current.getClientRects().length) void navigate(pathname.replace(/\/panels\/.*/, ''))
  }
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
          // Nothing in it makes the page longer: only what is inside moves, never the app with its bar.
          'relative flex h-[var(--seen,100dvh)] overflow-clip pt-(--above) pr-[env(safe-area-inset-right)] pl-[env(safe-area-inset-left)]',
          narrow && pathname !== '/chats' ? 'bg-background' : 'bg-sidebar',
          // The page has 8px of its own under it.
          !narrow && 'pb-[max(0px,calc(var(--below)-8px))]',
        )}
      >
        {docked && (
          <div
            ref={column}
            className={cn(
              'relative flex w-[280px] shrink-0 flex-col [--ring:var(--bg-app)] min-[800px]:w-[320px]',
              // The app already ends over the line at the bottom of a phone.
              !strip && '[--bar-from:10px] [--bar:calc(var(--bar-tall)+20px)] in-data-keyboard:[--bar:0px]',
              beside && 'split:hidden',
              whole && 'pointer-coarse:max-lg:hidden',
            )}
          >
            {list.open === '/messages' ? <MessagesPage beside /> : list.open === '/activity' ? <Rest part="ActivityPage" beside /> : <Sidebar full />}
            {list.open !== '/messages' && list.open !== '/activity' && <NewMenu floating />}
            {!strip && <BottomBar list={{ open: list.open, onOpen: openList }} />}
          </div>
        )}
        {!narrow && !docked && (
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
          {narrow && pathname === '/chats' && <NewMenu floating />}
          {bar && <BottomBar />}
        </main>
        {strip && <BottomBar side={strip} list={docked ? { open: list.open, onOpen: openList } : undefined} />}
        {strip && narrow && (
          // Under the clock, also when a call moves it down.
          <InStrip side={strip} className="top-[min(236px,calc(100%-248px))] [view-transition-name:you]">
            <YouLink className="glass size-12" />
          </InStrip>
        )}
      </div>
      {searching && <CommandPalette onClose={done} />}
      </PicturesProvider>
    </PaletteContext.Provider>
  )
}
