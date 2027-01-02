import { Bell } from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { Mascot } from '@/components/Mascot'
import type { Presence } from '@/lib/agents'
import { hueOf, initials } from '@/lib/identity'
import { moodOf } from '@/lib/mascots'
import { useMascot, usePicture } from '@/lib/pictures'
import { cn } from '@/lib/utils'

// Green is there and empty is not, whatever it is connected with.
const DOT: Record<Presence, string> = {
  online: 'bg-online',
  working: 'at-work bg-online',
  waiting: 'bg-attention-dot',
  key: 'bg-online',
  paused: 'bg-paused',
  offline: 'border-2 border-faint bg-[var(--ring)]',
}

// From here on a mascot has room to move.
const LIVELY = 64

interface Props {
  /** The person, or the agent's owner. */
  user: string
  name: string
  /** The agent's workspace, for its picture. */
  agent?: string
  kind?: 'person' | 'agent' | 'room' | 'notice' | 'outside'
  size?: number
  presence?: Presence
  /** Marks also who is not there. */
  offline?: boolean
  className?: string
}

/**
 * A round face for a person, a square for an agent, with their picture. Without one, a person has their initials and
 * an agent its mascot. It is decoration: the name next to it says who, and a word says how it is.
 */
export function Avatar({ user, name, agent, kind = 'person', size = 32, presence, offline, className }: Props) {
  const picture = usePicture(kind === 'agent' ? 'agent' : 'person', kind === 'agent' ? agent : kind === 'person' ? user : undefined)
  const mascot = useMascot(kind === 'agent' ? agent : undefined)
  const dot = presence && (offline || presence !== 'offline')
  const side = Math.min(14, Math.max(7, Math.round(size * 0.28)))
  return (
    <span
      aria-hidden
      className={cn(
        'relative grid shrink-0 place-items-center leading-none font-semibold select-none',
        kind === 'person' ? 'who rounded-full' : kind === 'outside' ? 'rounded-full border border-dashed border-faint text-muted-foreground' : 'rounded-[22%] text-muted-foreground',
        (kind === 'notice' || (kind === 'agent' && (picture || !mascot))) && 'border bg-raised',
        kind === 'room' && 'bg-hover font-medium',
        className,
      )}
      style={{
        // Larger where the letters are: index.css.
        width: `calc(${size}px * var(--face, 1))`,
        height: `calc(${size}px * var(--face, 1))`,
        fontSize: `calc(${size * (kind === 'person' || kind === 'outside' ? 0.38 : 0.46)}px * var(--face, 1))`,
        ['--who' as string]: hueOf(user),
      }}
    >
      <Picture src={picture} className={kind === 'person' ? 'rounded-full' : 'rounded-[22%]'}>
        {kind === 'notice' ? <Bell style={{ width: size * 0.5, height: size * 0.5 }} /> : kind === 'room' ? '#' : mascot ? <Mascot look={mascot} mood={moodOf(presence)} lively={size >= LIVELY} className="absolute inset-0 size-full" /> : kind === 'agent' ? (initials(name)[0] ?? '?') : initials(name)}
      </Picture>
      {dot && (
        <i
          data-presence={presence}
          className={cn('mark absolute -right-[2px] -bottom-[2px] rounded-full shadow-[0_0_0_2px_var(--ring)]', DOT[presence])}
          style={{ ['--side' as string]: `min(14px, calc(${side}px * var(--face, 1)))` }}
        />
      )}
    </span>
  )
}

/** An image that fills its place, or its children while there is none that loads. */
function Picture({ src, className, children }: { src?: string; className?: string; children: ReactNode }) {
  const [failed, setFailed] = useState<string>()
  if (!src || failed === src) return children
  return (
    <img
      src={src}
      alt=""
      draggable={false}
      className={cn('absolute inset-0 size-full object-cover', className)}
      onError={() => setFailed(src)}
    />
  )
}

/** A server's logo, or its initial. That of another server needs its address, src. */
export function ServerLogo({ id, name, src, size = 20 }: { id?: string; name: string; src?: string; size?: number }) {
  const known = usePicture('team', id)
  const picture = known ?? src
  return (
    <span
      aria-hidden
      className={cn(
        'relative grid shrink-0 place-items-center rounded-[25%] leading-none font-semibold',
        !picture && 'bg-primary text-primary-foreground',
      )}
      style={{ width: `calc(${size}px * var(--face, 1))`, height: `calc(${size}px * var(--face, 1))`, fontSize: `calc(${size * 0.55}px * var(--face, 1))` }}
    >
      <Picture src={picture} className="rounded-[25%]">
        {[...name][0]?.toUpperCase()}
      </Picture>
    </span>
  )
}

/** Says that someone is not of the server, but was brought to some of its channels. */
export function GuestBadge() {
  return (
    <span title="They only see the channels they are in" className="shrink-0 rounded border px-1 text-[11px] leading-4 font-medium text-muted-foreground">
      Guest
    </span>
  )
}

/** "your agent" or "Ana's agent", next to its name. A bot speaks for itself. */
export function AgentBadge({ owner, mine, bot }: { owner: string; mine: boolean; bot?: boolean }) {
  if (bot) return <BotBadge />
  return (
    <span className="shrink-0 text-[13px] font-normal tracking-normal whitespace-nowrap text-muted-foreground">
      {mine ? 'your agent' : `${owner}’s agent`}
    </span>
  )
}

export function BotBadge() {
  return (
    <span className="shrink-0 rounded border px-1 text-[11px] leading-4 font-medium text-muted-foreground">Bot</span>
  )
}
