import { useSyncExternalStore } from 'react'

const SLIM = '(max-width: 767px)'
// With a finger there is place for the list and a conversation from 640, as in a phone that unfolds, unless it is a
// phone on its side. The same is in index.css.
const NARROW = `(max-width: 639px), ${SLIM} and (pointer: fine), ${SLIM} and (pointer: none), ${SLIM} and (max-height: 499px)`

const list = (media: string) => (typeof window.matchMedia === 'function' ? window.matchMedia(media) : undefined)

const query = () => list(NARROW)

function subscribe(listener: () => void) {
  const q = query()
  q?.addEventListener('change', listener)
  return () => q?.removeEventListener('change', listener)
}

export const isNarrow = () => query()?.matches ?? false

/** A phone: one screen at a time, with the bar at the bottom. */
export function useNarrow(): boolean {
  return useSyncExternalStore(subscribe, isNarrow)
}

function subscribeSlim(listener: () => void) {
  const q = list(SLIM)
  q?.addEventListener('change', listener)
  return () => q?.removeEventListener('change', listener)
}

/** No place for two columns inside of a page, with the list beside it or without. */
export const useSlim = () => useSyncExternalStore(subscribeSlim, () => list(SLIM)?.matches ?? false)

const touch = () => list('(pointer: coarse)')

/** Whether one points with a finger: nothing can wait for the pointer to pass over it. */
export const isTouch = () => touch()?.matches ?? false

function onTouch(changed: () => void) {
  const q = touch()
  q?.addEventListener('change', changed)
  return () => q?.removeEventListener('change', changed)
}

export const useTouch = () => useSyncExternalStore(onTouch, isTouch)

const finger = () => list('(pointer: coarse) and (min-height: 500px)')

function onFinger(changed: () => void) {
  const q = finger()
  q?.addEventListener('change', changed)
  return () => q?.removeEventListener('change', changed)
}

/** One points with a finger and there is height for what is touched: not a phone on its side. */
export const useFinger = () => useSyncExternalStore(onFinger, () => finger()?.matches ?? false)
