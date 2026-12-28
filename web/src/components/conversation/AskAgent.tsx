import { Sparkles } from 'lucide-react'
import { useState } from 'react'

import { Avatar } from '@/components/Avatar'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { presenceOf, useTeamAgents, type Presence } from '@/lib/agents'
import type { Message } from '@/lib/api'
import { useAsk } from '@/lib/drafts'

const DOING: Record<Presence, string> = {
  online: 'free',
  key: 'free',
  working: 'working',
  waiting: 'needs you',
  paused: 'paused',
  offline: 'offline',
}

/** Offers the caller's agents to prepare the answer to a message. */
export function AskAgent({ message, open: starts = false, onClose }: { message: Message; open?: boolean; onClose?: () => void }) {
  const [opened, setOpened] = useState(false)
  const agents = useTeamAgents().data?.filter((a) => a.mine) ?? []
  const ask = useAsk(message.room_id, message.id)
  const open = starts || opened
  const close = () => {
    setOpened(false)
    onClose?.()
  }

  if (!open) {
    return (
      <Button variant="outline" size="sm" className="mt-1.5 mb-1" onClick={() => setOpened(true)}>
        <Sparkles aria-hidden /> Prepare with an agent
      </Button>
    )
  }
  return (
    <div role="group" aria-label="Prepare with an agent" className="mt-1.5 mb-1 max-w-sm rounded-lg border bg-card p-1">
      <p className="flex items-center justify-between gap-2 py-1 pr-1 pl-2 text-xs text-faint">
        It reads only this message, and you send the answer.
        <Button variant="ghost" size="sm" onClick={close}>
          Cancel
        </Button>
      </p>
      {agents.map((a) => (
        <button
          key={a.id}
          type="button"
          disabled={ask.isPending}
          className="flex min-h-9 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] hover:bg-hover max-md:min-h-11"
          onClick={() => ask.mutate(a.id, { onSuccess: close })}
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
