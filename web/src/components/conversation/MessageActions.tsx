import { Reply, Sparkles, X, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { AgentChoice, AskAgent, PREPARE } from '@/components/conversation/AskAgent'
import { Markdown } from '@/components/Markdown'
import { Sheet } from '@/components/Sheet'
import { Button } from '@/components/ui/button'
import { Menu, type MenuItem } from '@/components/ui/menu'
import { Tip } from '@/components/ui/tip'
import type { Message } from '@/lib/api'
import { learnHold, useKnowsHold } from '@/lib/hold'
import { useTouch } from '@/lib/media'
import { cn } from '@/lib/utils'

export const MORE = 'More about this message'

/** What one does with a message, over its corner while the pointer is on it. */
export function ActionBar({
  message,
  thread,
  ask,
  items,
  follows,
}: {
  message: Message
  /** Where one answers it, when one may. */
  thread?: string
  /** Offers an agent to prepare the answer. */
  ask: boolean
  /** The rest, behind the dots. */
  items: MenuItem[]
  follows?: boolean
}) {
  if (!thread && !ask && items.length === 0) return null
  return (
    <div
      className={cn(
        // Out of sight it lets the pointer reach what is under it.
        'pointer-events-none absolute right-2 z-10 flex items-center rounded-lg border bg-card p-0.5 opacity-0 shadow-sm',
        'group-hover:pointer-events-auto group-hover:opacity-100 has-focus-visible:pointer-events-auto has-focus-visible:opacity-100',
        'has-aria-expanded:pointer-events-auto has-aria-expanded:opacity-100 [&>[data-slot=button]]:size-7',
        follows ? '-top-3.5' : '-top-2',
      )}
    >
      {thread && (
        <Button asChild variant="ghost" size="icon" className="group/tip relative">
          <Link to={thread} aria-label="Reply">
            <Reply aria-hidden />
            <Tip>Reply</Tip>
          </Link>
        </Button>
      )}
      {ask && <AskAgent message={message} icon />}
      <Menu label={MORE} items={items} />
    </div>
  )
}

/** The same on a phone, where one holds the message. */
export function ActionSheet({
  message,
  name,
  me,
  ask,
  choosing: starts,
  items,
  onReply,
  onClose,
}: {
  message: Message
  /** Whose it is. */
  name: string
  me: string
  ask: boolean
  /** Starts by choosing the agent. */
  choosing: boolean
  items: MenuItem[]
  onReply?: () => void
  onClose: () => void
}) {
  const [choosing, setChoosing] = useState(starts)
  if (choosing) {
    return (
      <Sheet title={PREPARE} onClose={onClose}>
        <div className="px-3 text-[15px]">
          <AgentChoice message={message} onDone={onClose} />
        </div>
      </Sheet>
    )
  }
  const then = (act: () => void) => () => {
    onClose()
    act()
  }
  return (
    <Sheet title={name} onClose={onClose}>
      {/* Here its text can be selected, to take only a part, and its links held. */}
      {message.body && (
        <div className="mx-5 mb-2 max-h-28 overflow-y-auto overscroll-contain text-muted-foreground">
          <Markdown text={message.body} mentions={message.mentions} me={me} />
        </div>
      )}
      <ul aria-label={MORE} className="px-3">
        {onReply && <Action icon={Reply} label="Reply" onSelect={then(onReply)} />}
        {ask && <Action icon={Sparkles} label={PREPARE} onSelect={() => setChoosing(true)} />}
        {items.map((item) => (
          <Action key={item.label} {...item} onSelect={then(item.onSelect)} />
        ))}
      </ul>
    </Sheet>
  )
}

function Action({ icon: Icon, label, danger, apart, onSelect }: MenuItem & { icon?: LucideIcon }) {
  return (
    <li className={cn(apart && 'mt-1 border-t pt-1')}>
      <button
        type="button"
        className={cn(
          'flex h-12 w-full items-center gap-3.5 rounded-lg px-2 text-left text-[15px] active:bg-hover',
          danger && 'text-destructive',
        )}
        onClick={onSelect}
      >
        {Icon && <Icon className={cn('size-5 shrink-0', !danger && 'text-muted-foreground')} aria-hidden />}
        {label}
      </button>
    </li>
  )
}

/** Tells, until it is known, how one reaches that on a phone: nothing in sight says it. */
export function HoldHint() {
  const touch = useTouch()
  const known = useKnowsHold()
  if (!touch || known) return null
  return (
    <p className="mx-4 mb-2 flex items-center justify-between gap-2 rounded-lg bg-sunk pl-3 text-[13px] text-muted-foreground short:hidden">
      Hold a message to see what you can do with it.
      <Button variant="ghost" size="icon" aria-label="Got it" onClick={learnHold}>
        <X aria-hidden />
      </Button>
    </p>
  )
}
