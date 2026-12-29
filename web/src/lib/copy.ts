import { useState } from 'react'

/** Copies a text. `copied` is false when the browser refused: without HTTPS it offers no clipboard. */
export function useCopy() {
  const [copied, setCopied] = useState<boolean>()
  const copy = (text: string) =>
    void Promise.resolve(navigator.clipboard?.writeText(text).then(() => true) ?? false)
      .catch(() => false)
      .then(setCopied)
  return { copied, copy }
}
