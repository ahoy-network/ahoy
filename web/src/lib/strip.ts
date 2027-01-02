import { useSyncExternalStore } from 'react'

import { useFinger, useNarrow } from '@/lib/media'

export type Side = 'left' | 'right'

const WIDE = 64 // pixels: a corner or a camera takes less

/**
 * The side where a phone keeps a strip for its clock, as a closed iPhone Duo does. A phone on its side leaves as much
 * on both, and that is no strip.
 */
export function stripOf(left: number, right: number): Side | undefined {
  if (right >= WIDE && left < WIDE / 2) return 'right'
  if (left >= WIDE && right < WIDE / 2) return 'left'
  return undefined
}

let side: Side | undefined
let probe: HTMLElement | undefined
const listeners = new Set<() => void>()

/** Only CSS knows what the phone keeps, and it changes when it is opened, closed or turned. */
function look(): void {
  const { width, height } = probe!.getBoundingClientRect()
  const now = stripOf(height, width)
  if (now === side) return
  side = now
  listeners.forEach((l) => l())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  if (!probe && typeof ResizeObserver !== 'undefined') {
    probe = document.createElement('div')
    probe.setAttribute('aria-hidden', 'true')
    probe.style.cssText =
      'position:absolute;top:0;left:0;visibility:hidden;pointer-events:none;width:env(safe-area-inset-right,0px);height:env(safe-area-inset-left,0px)'
    document.body.append(probe)
    new ResizeObserver(look).observe(probe)
    look()
  }
  return () => void listeners.delete(listener)
}

/** Where there is place for the bar beside the page. Not every version of iOS gives it to a web app. */
export const useStrip = () => useSyncExternalStore(subscribe, () => side)

/**
 * Whether the bar chooses the list that is beside the page, as in an iPhone Duo that is open or an iPad. The bar is in
 * the strip or, without one, under the list.
 */
export function useDocked(): boolean {
  const strip = useStrip()
  const finger = useFinger()
  return !useNarrow() && (!!strip || finger)
}
