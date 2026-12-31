import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** A few views of the same thing, one at a time. */
export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
  className,
}: {
  label: string
  value: T
  options: { value: T; label: ReactNode }[]
  onChange: (value: T) => void
  className?: string
}) {
  return (
    <div role="group" aria-label={label} className={cn('flex flex-wrap gap-1', className)}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={o.value === value}
          className={cn(
            'h-8 shrink-0 rounded-md px-2.5 text-[13px] font-medium text-muted-foreground outline-none hover:bg-hover focus-visible:ring-[3px] focus-visible:ring-ring/50 finger:h-9 finger:rounded-full finger:border finger:px-3.5',
            o.value === value && 'bg-selected text-foreground hover:bg-selected',
          )}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}
