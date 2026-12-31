import { useSyncExternalStore } from 'react'

const NARROW = '(max-width: 767px)'

const query = () => (typeof window.matchMedia === 'function' ? window.matchMedia(NARROW) : undefined)

function subscribe(listener: () => void) {
  const list = query()
  list?.addEventListener('change', listener)
  return () => list?.removeEventListener('change', listener)
}

export const isNarrow = () => query()?.matches ?? false

/** A phone: one screen at a time, with the bar at the bottom. */
export function useNarrow(): boolean {
  return useSyncExternalStore(subscribe, isNarrow)
}

const touch = () => (typeof window.matchMedia === 'function' ? window.matchMedia('(pointer: coarse)') : undefined)

/** Whether one points with a finger: nothing can wait for the pointer to pass over it. */
export const isTouch = () => touch()?.matches ?? false

function onTouch(changed: () => void) {
  const q = touch()
  q?.addEventListener('change', changed)
  return () => q?.removeEventListener('change', changed)
}

export const useTouch = () => useSyncExternalStore(onTouch, isTouch)
