import { useSyncExternalStore } from 'react'

const NARROW = '(max-width: 767px)'

const query = () => (typeof window.matchMedia === 'function' ? window.matchMedia(NARROW) : undefined)

function subscribe(listener: () => void) {
  const list = query()
  list?.addEventListener('change', listener)
  return () => list?.removeEventListener('change', listener)
}

/** A phone: one screen at a time, with the bar at the bottom. */
export function useNarrow(): boolean {
  return useSyncExternalStore(subscribe, () => query()?.matches ?? false)
}
