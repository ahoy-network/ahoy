import { useEffect, useSyncExternalStore } from 'react'

interface Now<T> {
  value?: T
  /** It did not come: there is no network, or a deploy took it away. */
  failed?: boolean
}

/** A part of the web that comes after the first page. Once it is here, it is drawn at once. */
export function later<T>(load: () => Promise<T>) {
  let now: Now<T> = {}
  let asked: Promise<void> | undefined
  const listeners = new Set<() => void>()
  const set = (next: Now<T>) => {
    now = next
    listeners.forEach((tell) => tell())
  }
  const subscribe = (tell: () => void) => {
    listeners.add(tell)
    return () => void listeners.delete(tell)
  }
  const ask = () =>
    (asked ??= load().then(
      (value) => set({ value }),
      () => {
        asked = undefined
        set({ failed: true })
      },
    ))
  const useIt = (): Now<T> => {
    const { value, failed } = useSyncExternalStore(subscribe, () => now)
    useEffect(() => {
      if (!value) void ask()
    }, [value])
    return { value, failed }
  }
  return { ask, useIt }
}
