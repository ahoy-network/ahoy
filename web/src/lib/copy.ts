import { useEffect, useState } from 'react'

const SHOWN = 2500 // milliseconds that it says so

/** Copies a text. `copied` is false when the browser refused: without HTTPS it offers no clipboard. */
export function useCopy() {
  const [copied, setCopied] = useState<boolean>()
  useEffect(() => {
    if (!copied) return
    const timer = setTimeout(() => setCopied(undefined), SHOWN)
    return () => clearTimeout(timer)
  }, [copied])
  const copy = (text: string) =>
    void Promise.resolve(navigator.clipboard?.writeText(text).then(() => true) ?? false)
      .catch(() => false)
      .then(setCopied)
  return { copied, copy }
}
