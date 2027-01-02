import { cn } from '@/lib/utils'

/** How many are new, in a bubble at the end of a row. */
export function Count({ value, className }: { value: number; className?: string }) {
  return (
    <span
      className={cn(
        'grid h-[18px] min-w-[18px] shrink-0 place-items-center rounded-full bg-primary px-1.5 text-[11px] leading-none font-semibold text-primary-foreground tabular-nums finger:h-[22px] finger:min-w-[22px] finger:text-xs',
        className,
      )}
    >
      {value > 99 ? '99+' : value}
    </span>
  )
}
