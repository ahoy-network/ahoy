import { useQuery } from '@tanstack/react-query'

import { fetchPanels, openPanel, type Panel, type Room } from '@/lib/api'
import { roomKeys } from '@/lib/rooms'

// It is code of others in an address of its own, which `allow-same-origin` lets
// it keep. A window that it opens, as to sign in somewhere, is a common one.
export const SANDBOX = 'allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox'

/** How the address of the page names one. */
export const idOfPanel = (p: Pick<Panel, 'source' | 'page'>) => `${p.source}/${p.page}`

/**
 * Fails while a browser cannot reach the address of a panel. A new one may have
 * no certificate until somebody asks for it, and a frame does not say that it
 * could not load. Any answer will do: it is of another site, so it is not read.
 */
export async function reachPanel(address: string): Promise<true> {
  await fetch(new URL('/.ahoy/panel.js', address).href, {
    mode: 'no-cors',
    cache: 'no-store',
    credentials: 'omit',
    referrerPolicy: 'no-referrer',
    signal: AbortSignal.timeout(10_000),
  })
  return true
}

/** Has the address of a panel ready for the first person who opens it. If it cannot, opening it does. */
export const warmPanel = (room: string, panel: Panel) =>
  openPanel(room, panel).then(({ address }) => reachPanel(address)).catch(() => undefined)

/** The panels that are shown in a channel to the caller, and whether they are not known yet. A direct message has none. */
export function usePanels(room: Room): { panels: Panel[]; loading: boolean } {
  const all = useQuery({ queryKey: roomKeys.panels(room.id), queryFn: () => fetchPanels(room.id), enabled: room.kind === 'room' })
  return { panels: all.data?.filter((p) => p.shown) ?? [], loading: all.isLoading }
}
