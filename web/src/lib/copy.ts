import { useEffect, useState } from 'react'

const SHOWN = 2500 // milliseconds that it says so

/**
 * Copies a text. `copied` is false when the browser refused: without HTTPS it offers no clipboard. That stays, because
 * the person may have to copy by hand, unless it is `brief`.
 */
export function useCopy(brief = false) {
  const [copied, setCopied] = useState<boolean>()
  useEffect(() => {
    if (copied === undefined || (!copied && !brief)) return
    const timer = setTimeout(() => setCopied(undefined), SHOWN)
    return () => clearTimeout(timer)
  }, [copied, brief])
  const copy = (text: string) =>
    void Promise.resolve(navigator.clipboard?.writeText(text).then(() => true) ?? false)
      .catch(() => false)
      .then(setCopied)
  return { copied, copy }
}
