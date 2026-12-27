import { useState } from 'react'

import { Button } from '@/components/ui/button'

/** A button that asks again before doing something hard to undo. */
export function ConfirmButton({
  label,
  question,
  disabled,
  onConfirm,
}: {
  label: string
  question: string
  disabled?: boolean
  onConfirm: () => void
}) {
  const [asking, setAsking] = useState(false)

  if (!asking) {
    return (
      <Button variant="outline" size="sm" disabled={disabled} onClick={() => setAsking(true)}>
        {label}
      </Button>
    )
  }
  return (
    <span role="group" aria-label={question} className="inline-flex flex-wrap items-center gap-2 text-sm">
      {question}
      <Button
        variant="destructive"
        size="sm"
        autoFocus
        disabled={disabled}
        onClick={() => {
          setAsking(false)
          onConfirm()
        }}
      >
        {label}
      </Button>
      <Button variant="ghost" size="sm" onClick={() => setAsking(false)}>
        Cancel
      </Button>
    </span>
  )
}
