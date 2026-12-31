import type { Room } from '@/lib/api'
import { cn } from '@/lib/utils'

/** Channels to choose from; the fixed ones are always chosen. */
export function RoomChips({
  label,
  rooms,
  chosen,
  fixed,
  disabled,
  onToggle,
}: {
  label: string
  rooms: Room[]
  chosen: (room: Room) => boolean
  fixed?: (room: Room) => boolean
  disabled?: boolean
  onToggle: (room: Room) => void
}) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-1.5">
      {rooms.map((r) => {
        const always = !!fixed?.(r)
        const on = always || chosen(r)
        return (
          <button
            key={r.id}
            type="button"
            aria-pressed={on}
            disabled={disabled || always}
            title={always ? 'Everyone starts in this channel' : undefined}
            className={cn(
              'h-7 max-w-full truncate rounded-md border border-input bg-raised px-2.5 text-[13px] text-muted-foreground hover:bg-hover disabled:opacity-60 finger:h-10',
              on && 'border-foreground font-medium text-foreground',
            )}
            onClick={() => onToggle(r)}
          >
            #{r.slug}
          </button>
        )
      })}
    </div>
  )
}
