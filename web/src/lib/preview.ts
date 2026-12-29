import { useDeferredValue, useMemo, useState } from 'react'

import { isFormatted } from '@/lib/markdown'

export interface PreviewState {
  /** There is something that a preview would show in another way. */
  offered: boolean
  on: boolean
  set: (on: boolean) => void
}

/** Whether a text being written is shown as others will see it. */
export function usePreview(text: string): PreviewState {
  const late = useDeferredValue(text)
  const formatted = useMemo(() => isFormatted(late), [late])
  const [wanted, set] = useState(false)
  // Once sent or emptied, one goes back to writing.
  if (wanted && !text.trim()) set(false)
  const on = wanted && !!text.trim()
  return { offered: formatted || on, on, set }
}

const KEY = 'ahoy.format-bar'

/** Whether the person keeps the buttons of the format at hand, in this browser. */
export function useFormatBar(): [boolean, (on: boolean) => void] {
  const [on, set] = useState(() => localStorage.getItem(KEY) === 'on')
  return [
    on,
    (next) => {
      if (next) localStorage.setItem(KEY, 'on')
      else localStorage.removeItem(KEY)
      set(next)
    },
  ]
}
