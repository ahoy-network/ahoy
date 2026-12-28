import type { Presence } from '@/lib/agents'
import { hueOf, initials } from '@/lib/identity'
import { cn } from '@/lib/utils'

const DOT: Record<Presence, string> = {
  online: 'bg-online',
  working:
    'bg-online after:absolute after:-inset-1 after:animate-spin after:rounded-full after:border-2 after:border-online after:border-t-transparent after:border-l-transparent',
  waiting:
    "grid place-items-center bg-attention-dot text-[9px] leading-none font-bold text-[oklch(.25_.05_60)] not-italic before:content-['!']",
  key: 'border-[2.5px] border-online bg-[var(--ring)]',
  paused: 'border-[1.5px] border-[oklch(.45_.1_60)] bg-paused',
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
 * A round face for a person, a rounded square for an agent in its owner's
 * hue. It is decoration: the name next to it says who.
 */
export function Avatar({ user, name, kind = 'person', size = 36, presence, className }: Props) {
  const dot = presence && presence !== 'offline'
  return (
    <span
      aria-hidden
      className={cn(
        'relative grid shrink-0 place-items-center font-semibold select-none',
        kind === 'room' ? 'rounded-[28%] bg-hover font-medium text-muted-foreground' : 'who',
        kind === 'agent' ? 'rounded-[28%]' : kind === 'person' && 'rounded-full',
        className,
      )}
      style={{
        width: size,
        height: size,
        fontSize: size * (kind === 'person' ? 0.4 : 0.46),
        ['--who' as string]: hueOf(user),
      }}
    >
      {kind === 'room' ? '#' : kind === 'agent' ? (initials(name)[0] ?? '?') : initials(name)}
      {dot && (
        <i
          className={cn('absolute -right-[3px] -bottom-[3px] rounded-full shadow-[0_0_0_2.5px_var(--ring)]', DOT[presence])}
          style={{ width: Math.max(10, size * 0.32), height: Math.max(10, size * 0.32) }}
        />
      )}
    </span>
  )
}

/** "your agent" or "Ana's agent", in the owner's hue. */
export function AgentBadge({ user, owner, mine }: { user: string; owner: string; mine: boolean }) {
  return (
    <span
      className="who-badge inline-flex h-5 shrink-0 items-center rounded-md px-[7px] text-[11.5px] font-semibold whitespace-nowrap"
      style={{ ['--who' as string]: hueOf(user) }}
    >
      {mine ? 'your agent' : `${owner}’s agent`}
    </span>
  )
}
