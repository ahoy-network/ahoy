import { cn } from '@/lib/utils'

/** A few views of the same thing, one at a time. */
export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: T
  options: { value: T; label: string }[]
  onChange: (value: T) => void
}) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-1">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={o.value === value}
          className={cn(
            'h-8 rounded-md px-2.5 text-[13px] font-medium text-muted-foreground outline-none hover:bg-hover focus-visible:ring-[3px] focus-visible:ring-ring/50 max-md:h-10',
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
