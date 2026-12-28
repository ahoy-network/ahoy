import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** Settings one under another, each saying what it does. */
export function Rows({ label, children }: { label: string; children: ReactNode }) {
  return (
    <ul aria-label={label} className="divide-y overflow-hidden rounded-lg border">
      {children}
    </ul>
  )
}

export function Row({ title, hint, children }: { title: string; hint?: ReactNode; children?: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center gap-x-3.5 gap-y-2 px-4 py-3">
      <div className="min-w-0 flex-1">
        <p className="font-medium">{title}</p>
        {hint && <p className="text-[13px] text-muted-foreground">{hint}</p>}
      </div>
      {children}
    </li>
  )
}

/** On or off, at once. */
export function Switch({
  label,
  checked,
  disabled,
  onChange,
}: {
  label: string
  checked: boolean
  disabled?: boolean
  onChange: (checked: boolean) => void
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-label={label}
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cn(
        'relative h-[18px] w-[30px] shrink-0 rounded-full bg-input transition-colors outline-none before:absolute before:-inset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50',
        checked && 'bg-online',
      )}
    >
      <span
        aria-hidden
        className={cn(
          'absolute top-0.5 left-0.5 size-3.5 rounded-full bg-white transition-transform',
          checked && 'translate-x-3',
        )}
      />
    </button>
  )
}
