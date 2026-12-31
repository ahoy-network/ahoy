import { useState } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const MAX = 500 // characters, as the server counts them

interface Props {
  /** What it does, as the button that opened it. */
  label: string
  agent: string
  disabled: boolean
  onRefuse: (reason: string) => void
  onCancel: () => void
}

/** Says no to something of an agent, and why when one wants to. It takes the place of the other buttons. */
export function Refuse({ label, agent, disabled, onRefuse, onCancel }: Props) {
  const [reason, setReason] = useState('')
  return (
    <form
      className="w-full space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        onRefuse(reason.trim())
      }}
    >
      <Input
        autoFocus
        aria-label="Why not"
        placeholder="Why not? (optional)"
        maxLength={MAX}
        value={reason}
        disabled={disabled}
        onChange={(e) => setReason(e.target.value)}
      />
      <div className="flex items-center justify-end gap-1.5">
        <p className="min-w-0 flex-1 text-xs text-faint">{agent} reads what you write.</p>
        <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={onCancel}>
          Cancel
        </Button>
        <Button size="sm" disabled={disabled}>
          {label}
        </Button>
      </div>
    </form>
  )
}
