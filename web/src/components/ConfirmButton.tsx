import { useState } from 'react'

import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'

/** A button that asks again before doing something hard to undo. */
export function ConfirmButton({
  label,
  question,
  danger,
  disabled,
  onConfirm,
}: {
  label: string
  question: string
  /** What it does cannot be undone. */
  danger?: boolean
  disabled?: boolean
  onConfirm: () => void
}) {
  const [asking, setAsking] = useState(false)

  if (!asking) {
    return (
      <Button
        variant="outline"
        size="sm"
        className={danger ? 'text-destructive hover:text-destructive' : undefined}
        disabled={disabled}
        onClick={() => setAsking(true)}
      >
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

/** Asks again before doing something chosen in a menu. */
export function ConfirmDialog({
  title,
  action,
  danger,
  pending,
  error,
  onConfirm,
  onClose,
  children,
}: {
  title: string
  action: string
  danger?: boolean
  pending: boolean
  error: Error | null
  onConfirm: () => void
  onClose: () => void
  children: React.ReactNode
}) {
  return (
    <Dialog
      title={title}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant={danger ? 'destructive' : 'default'} disabled={pending} onClick={onConfirm}>
            {action}
          </Button>
        </>
      }
    >
      <p>{children}</p>
      <FormError error={error} />
    </Dialog>
  )
}
