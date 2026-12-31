import { useQuery } from '@tanstack/react-query'

import { fetchPanels, type Panel, type Room } from '@/lib/api'
import { roomKeys } from '@/lib/rooms'

/** How the address of the page names one. */
export const idOfPanel = (p: Pick<Panel, 'source' | 'page'>) => `${p.source}/${p.page}`

/** The panels that are shown in a channel to the caller, and whether they are not known yet. A direct message has none. */
export function usePanels(room: Room): { panels: Panel[]; loading: boolean } {
  const all = useQuery({ queryKey: roomKeys.panels(room.id), queryFn: () => fetchPanels(room.id), enabled: room.kind === 'room' })
  return { panels: all.data?.filter((p) => p.shown) ?? [], loading: all.isLoading }
}
