import { useQuery } from '@tanstack/react-query'
import { Maximize2, Minimize2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'

import { BackLink } from '@/components/BackLink'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { fetchPanels, openPanel, type Panel, type Room } from '@/lib/api'
import { useNarrow } from '@/lib/media'
import { idOfPanel, reachPanel } from '@/lib/panels'
import { pathOf, roomKeys } from '@/lib/rooms'
import { currentTheme } from '@/lib/theme'

// It is code of others in an address of its own, which `allow-same-origin` lets
// it keep. A window that it opens, as to sign in somewhere, is a common one.
const SANDBOX = 'allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox'

/** A panel of a connector. Above it, always, whose it is: what is inside may look like anything. */
export function PanelFrame({ room, panel, wider }: { room: Room; panel: Panel; /** It is beside the conversation. */ wider?: boolean }) {
  const frame = useRef<HTMLIFrameElement>(null)
  const { source, page } = panel
  // On a phone it already fills the screen, so there is nothing to choose.
  const narrow = useNarrow()
  const opened = useQuery({
    queryKey: ['panel', room.id, source, page],
    queryFn: () => openPanel(room.id, { source, page }),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const address = opened.data?.address
  const reached = useQuery({
    queryKey: ['panel-address', address],
    queryFn: () => reachPanel(address!),
    enabled: !!address,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchInterval: (q) => (q.state.data ? false : 3000),
  })
  const late = !reached.data && reached.errorUpdateCount > 0
  const [loaded, setLoaded] = useState(false)

  useEffect(() => {
    if (!address) return
    const origin = new URL(address).origin
    const say = (what: object) => frame.current?.contentWindow?.postMessage(what, origin)
    const dress = () => say({ type: 'ahoy:theme', theme: currentTheme() })
    const onMessage = (e: MessageEvent<{ type?: unknown } | null>) => {
      if (!frame.current || e.source !== frame.current.contentWindow || e.origin !== origin) return
      if (e.data?.type === 'ahoy:ready') {
        setLoaded(true)
        dress()
      }
      if (e.data?.type !== 'ahoy:who') return
      openPanel(room.id, { source, page }).then(
        ({ token, viewer, expires_in }) => say({ type: 'ahoy:viewer', token, viewer, expires_in }),
        () => say({ type: 'ahoy:viewer' }),
      )
    }
    window.addEventListener('message', onMessage)
    const looks = new MutationObserver(dress)
    looks.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
    return () => {
      window.removeEventListener('message', onMessage)
      looks.disconnect()
    }
  }, [address, room.id, source, page])

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div className="flex min-h-10 shrink-0 items-center gap-2 border-b pr-2 pl-5 text-[13px] text-muted-foreground">
        <p className="min-w-0 flex-1 truncate">
          {panel.name} · by {panel.connector}, not by Ahoy
        </p>
        {!narrow && (
          <Button asChild variant="ghost" size="icon">
            {wider ? (
              <Link to={`${pathOf(room)}/panels/${idOfPanel(panel)}`} aria-label={`Open ${panel.name} in the whole page`}>
                <Maximize2 aria-hidden />
              </Link>
            ) : (
              <BackLink to={`${pathOf(room)}?details=${idOfPanel(panel)}`} aria-label={`Open ${panel.name} beside the conversation`}>
                <Minimize2 aria-hidden />
              </BackLink>
            )}
          </Button>
        )}
      </div>
      {opened.error && (
        <div className="space-y-3 p-5">
          <FormError error={opened.error} />
          <Button variant="outline" size="sm" onClick={() => void opened.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {!opened.error && late && (
        <div role="status" className="space-y-3 p-5 text-sm text-muted-foreground">
          <p>{panel.name} does not answer yet. The first time, it may take a minute or two. It opens by itself when it is ready.</p>
          <Button variant="outline" size="sm" disabled={reached.isFetching} onClick={() => void reached.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {!opened.error && !loaded && !late && (
        <p role="status" className="absolute inset-x-0 top-10 p-5 text-sm text-muted-foreground">
          Opening…
        </p>
      )}
      {address && reached.data && (
        <iframe
          ref={frame}
          title={panel.name}
          src={address}
          onLoad={() => setLoaded(true)}
          sandbox={SANDBOX}
          referrerPolicy="no-referrer"
          className="relative min-h-0 w-full flex-1 border-0"
        />
      )}
    </div>
  )
}

/** One with the whole page for itself. */
export function PanelAlone({ room, id }: { room: Room; id: string }) {
  const all = useQuery({ queryKey: roomKeys.panels(room.id), queryFn: () => fetchPanels(room.id) })
  const panel = all.data?.find((p) => p.shown && idOfPanel(p) === id)
  if (panel) return <PanelFrame room={room} panel={panel} />
  return (
    <div className="p-5">
      {all.data && <p className="text-sm text-muted-foreground">This panel is not in the channel, or you don’t have access to it.</p>}
      <FormError error={all.error} />
    </div>
  )
}
