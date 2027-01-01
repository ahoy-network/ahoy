import type { ReactNode } from 'react'

import { Select, type Option } from '@/components/ui/select'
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
      <div className="min-w-0 flex-1 basis-60">
        <p className="font-medium">{title}</p>
        {hint && <p className="text-[13px] text-muted-foreground">{hint}</p>}
      </div>
      {children}
    </li>
  )
}

/** A setting with a few answers, saved at once. Under its title goes `hint` or, without it, what the answer in force means. */
export function SelectRow<T extends string | number>({
  title,
  hint,
  value,
  options,
  readOnly,
  disabled,
  onChange,
}: {
  title: string
  hint?: ReactNode
  value: T
  options: Option<T>[]
  /** The caller may only see it. */
  readOnly?: boolean
  disabled?: boolean
  onChange: (value: T) => void
}) {
  const now = options.find((o) => o.value === value)
  return (
    <Row title={title} hint={hint ?? now?.hint}>
      {readOnly ? (
        <Answer>{now?.label}</Answer>
      ) : (
        <Select
          aria-label={title}
          className="max-sm:w-full"
          value={value}
          options={options}
          disabled={disabled}
          onChange={onChange}
        />
      )}
    </Row>
  )
}

/** A setting that is on or off, saved at once. */
export function SwitchRow({
  title,
  hint,
  checked,
  readOnly,
  disabled,
  onChange,
}: {
  title: string
  hint?: ReactNode
  checked: boolean
  readOnly?: boolean
  disabled?: boolean
  onChange: (checked: boolean) => void
}) {
  return (
    <Row title={title} hint={hint}>
      {readOnly ? (
        <Answer>{checked ? 'On' : 'Off'}</Answer>
      ) : (
        <Switch label={title} checked={checked} disabled={disabled} onChange={onChange} />
      )}
    </Row>
  )
}

/** What a setting has, for whoever may not change it. */
export const Answer = ({ children }: { children: ReactNode }) => <span className="text-[13px] text-muted-foreground">{children}</span>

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
        'relative h-[18px] w-[30px] shrink-0 rounded-full bg-input finger:h-7 finger:w-12 transition-colors outline-none before:absolute before:-inset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50',
        checked && 'bg-online',
      )}
    >
      <span
        aria-hidden
        className={cn(
          'absolute top-0.5 left-0.5 size-3.5 rounded-full bg-white transition-transform finger:size-6',
          checked && 'translate-x-3 finger:translate-x-5',
        )}
      />
    </button>
  )
}
