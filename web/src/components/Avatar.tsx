import type { Presence } from '@/lib/agents'
import { hueOf, initials } from '@/lib/identity'
import { cn } from '@/lib/utils'

const DOT: Record<Presence, string> = {
  online: 'bg-online',
  working: 'bg-info',
  waiting: 'bg-attention-dot',
  key: 'border-2 border-online bg-[var(--ring)]',
  paused: 'bg-paused',
  offline: '',
}

interface Props {
  /** The person, or the agent's owner. */
  user: string
  name: string
  kind?: 'person' | 'agent' | 'room'
  size?: number
  presence?: Presence
  className?: string
}

/**
 * A round face for a person, an outlined square for an agent. It is
 * decoration: the name next to it says who, and a word says how it is.
 */
export function Avatar({ user, name, kind = 'person', size = 32, presence, className }: Props) {
  const dot = presence && presence !== 'offline'
  const side = Math.max(7, Math.round(size * 0.28))
  return (
    <span
      aria-hidden
      className={cn(
        'relative grid shrink-0 place-items-center leading-none font-semibold select-none',
        kind === 'person' ? 'who rounded-full' : 'rounded-[22%] text-muted-foreground',
        kind === 'agent' && 'border bg-raised',
        kind === 'room' && 'bg-hover font-medium',
        className,
      )}
      style={{
        width: size,
        height: size,
        fontSize: size * (kind === 'person' ? 0.38 : 0.46),
        ['--who' as string]: hueOf(user),
      }}
    >
      {kind === 'room' ? '#' : kind === 'agent' ? (initials(name)[0] ?? '?') : initials(name)}
      {dot && (
        <i
          className={cn('absolute -right-[2px] -bottom-[2px] rounded-full shadow-[0_0_0_2px_var(--ring)]', DOT[presence])}
          style={{ width: side, height: side }}
        />
      )}
    </span>
  )
}

/** "your agent" or "Ana's agent", next to its name. */
export function AgentBadge({ owner, mine }: { owner: string; mine: boolean }) {
  return (
    <span className="shrink-0 text-[13px] font-normal tracking-normal whitespace-nowrap text-muted-foreground">
      {mine ? 'your agent' : `${owner}’s agent`}
    </span>
  )
}
