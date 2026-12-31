import { Sparkles } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

import { Avatar } from '@/components/Avatar'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Popover } from '@/components/ui/popover'
import { Tip } from '@/components/ui/tip'
import { presenceOf, useTeamAgents, type Presence } from '@/lib/agents'
import type { Message } from '@/lib/api'
import { useAsk } from '@/lib/drafts'

export const PREPARE = 'Prepare with an agent'

const DOING: Record<Presence, string> = {
  online: 'free',
  key: 'free',
  working: 'working',
  waiting: 'needs you',
  paused: 'paused',
  offline: 'offline',
}

/** Offers the caller's agents to prepare the answer to a message: as an icon among its actions, or in plain sight. */
export function AskAgent({
  message,
  icon,
  onOpen,
}: {
  message: Message
  icon?: boolean
  /** Shows the agents somewhere else. */
  onOpen?: () => void
}) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  return (
    <>
      <Button
        ref={button}
        variant={icon ? 'ghost' : 'outline'}
        size={icon ? 'icon' : 'sm'}
        className={icon ? 'group/tip relative' : 'mt-1.5 mb-1'}
        aria-label={icon ? PREPARE : undefined}
        aria-expanded={open}
        onClick={onOpen ?? (() => setOpen(!open))}
      >
        <Sparkles aria-hidden /> {icon ? <Tip>{PREPARE}</Tip> : PREPARE}
      </Button>
      {open && (
        <Popover anchor={button} align={icon ? 'end' : 'start'} className="w-80" onClose={() => setOpen(false)}>
          <AgentChoice message={message} onDone={() => setOpen(false)} />
        </Popover>
      )}
    </>
  )
}

/** The caller's agents, to choose the one that prepares the answer. */
export function AgentChoice({ message, onDone }: { message: Message; onDone: () => void }) {
  const agents = useTeamAgents().data?.filter((a) => a.mine) ?? []
  const ask = useAsk(message.room_id, message.id)
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => list.current?.querySelector('button')?.focus(), [])
  return (
    <div ref={list} role="group" aria-label={PREPARE} className="min-h-0 overflow-y-auto">
      <p className="px-2 pt-1 pb-1.5 text-xs text-faint">It reads only this message, and you send the answer.</p>
      {agents.map((a) => (
        <button
          key={a.id}
          type="button"
          disabled={ask.isPending}
          className="flex min-h-9 w-full items-center gap-2 rounded-md px-2 text-left hover:bg-hover focus-visible:bg-hover focus-visible:outline-none finger:min-h-12"
          onClick={() => ask.mutate(a.id, { onSuccess: onDone })}
        >
          <Avatar user={a.owner_id} agent={a.id} name={a.name || a.handle} kind="agent" size={18} />
          <span className="min-w-0 flex-1 truncate">{a.name || a.handle}</span>{' '}
          <span className="shrink-0 text-xs text-faint">{DOING[presenceOf(a)]}</span>
        </button>
      ))}
      <FormError error={ask.error} />
    </div>
  )
}
