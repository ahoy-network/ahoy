import { ChevronLeft, SquarePen } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { BackLink } from '@/components/BackLink'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { Room } from '@/lib/api'
import { idOfPage, usePagesBeside, type PageBeside } from '@/lib/botPages'
import { useBotTurns, useTimeLeft, useTurnChange, type TurnNow } from '@/lib/turns'
import { cn } from '@/lib/utils'

const MAX = 500 // characters of a note, as the server counts them

interface TurnBarProps {
  bot: string
  of: string
  turn: TurnNow
  disabled?: boolean
  /** All that is over a page that fills a phone: it leaves the page too. */
  slim?: boolean
  children?: ReactNode
}

/** Who has the control of what a bot shares with its person, and how to change it. */
export function TurnBar({ bot, of, turn, disabled, slim, children }: TurnBarProps) {
  const change = useTurnChange(bot, turn.place)
  // How the last one ended only matters to who had it here.
  const [had, setHad] = useState(false)
  const [noting, setNoting] = useState(false)
  if (turn.state !== 'bot' && !had) setHad(true)
  if (turn.state !== 'taken' && noting) setNoting(false)
  const busy = change.isPending

  return (
    <>
      <div
        role="group"
        aria-label={`Control of ${of}`}
        className="flex min-h-10 flex-wrap items-center justify-end gap-x-2 gap-y-1 py-1 text-[13px]"
      >
        {turn.state === 'taken' ? (
          <Taken of={of} until={turn.until} slim={slim}>
            {(last) => (
              <>
                {children}
                {last && (
                  <Button size="sm" variant="outline" disabled={busy} onClick={() => change.mutate({ do: 'extend' })}>
                    More time
                  </Button>
                )}
                {!noting && (
                  <>
                    <Button size={slim ? 'icon' : 'sm'} variant="ghost" disabled={busy} aria-label="Add a note" onClick={() => setNoting(true)}>
                      {slim ? <SquarePen aria-hidden /> : 'Add a note'}
                    </Button>
                    <Button size="sm" disabled={busy} onClick={() => change.mutate({ do: 'give' })}>
                      Give back
                    </Button>
                  </>
                )}
              </>
            )}
          </Taken>
        ) : turn.state === 'stopping' ? (
          <>
            <p role="status" className="min-w-0 flex-1 basis-40">
              Stopping {of}…
            </p>
            <Buttons>
              {children}
              <Button size="sm" variant="ghost" disabled={busy} onClick={() => change.mutate({ do: 'give' })}>
                Cancel
              </Button>
            </Buttons>
          </>
        ) : (
          <>
            <p role="status" className="min-w-0 flex-1 basis-40 text-muted-foreground">
              {(had && ENDED[turn.ended]?.(of)) || `${of} has the control. You can only look`}
            </p>
            <Buttons>
              {children}
              <Button size="sm" disabled={busy || disabled} onClick={() => change.mutate({ do: 'take' })}>
                Take control
              </Button>
            </Buttons>
          </>
        )}
      </div>
      {noting && <Note of={of} disabled={busy} onGive={(note) => change.mutate({ do: 'give', note })} onCancel={() => setNoting(false)} />}
      <FormError error={change.error} />
    </>
  )
}

const ENDED: Partial<Record<TurnNow['ended'], (of: string) => string>> = {
  time: (of) => `Your time ended. ${of} has the control again`,
  restarted: (of) => `${of} started again, and has the control`,
  unstopped: (of) => `${of} did not stop, so it still has the control. Try again, or restart it`,
}

/** They go to another line together. */
function Buttons({ children }: { children: ReactNode }) {
  return <div className="flex shrink-0 items-center gap-2">{children}</div>
}

function Taken({ of, until, slim, children }: { of: string; until: number; slim?: boolean; children: (last: boolean) => ReactNode }) {
  const { text, last } = useTimeLeft(until)
  if (slim) {
    return (
      <>
        <Button asChild variant="ghost" size="icon">
          <BackLink to="?" aria-label="Close details">
            <ChevronLeft aria-hidden />
          </BackLink>
        </Button>
        <p role={last ? 'status' : undefined} className={cn('min-w-0 flex-1 truncate font-medium', last && 'text-attention')}>
          <span className="sr-only">You have the control of {of}. </span>
          {/* Said once, and not each second. */}
          {last && <span className="sr-only">{of} takes it back when the time ends</span>}
          <span aria-hidden={last || undefined} className="tabular-nums">
            {text}
          </span>{' '}
          {!last && <span className="font-normal text-muted-foreground">left</span>}
        </p>
        <Buttons>{children(last)}</Buttons>
      </>
    )
  }
  return (
    <>
      <p className={cn('min-w-0 flex-1 basis-40 font-medium', last && 'text-attention')}>
        You have the control of {of} <span className="font-normal tabular-nums">{text}</span>
        {last && (
          <span role="status" className="block font-normal">
            {of} takes it back when the time ends
          </span>
        )}
      </p>
      <Buttons>{children(last)}</Buttons>
    </>
  )
}

function Note({ of, disabled, onGive, onCancel }: { of: string; disabled: boolean; onGive: (note: string) => void; onCancel: () => void }) {
  const [note, setNote] = useState('')
  return (
    <form
      className="flex flex-wrap items-center gap-1.5 pb-2"
      onSubmit={(e) => {
        e.preventDefault()
        onGive(note.trim())
      }}
    >
      <Input
        autoFocus
        className="min-w-40 flex-1"
        aria-label={`Note for ${of}`}
        placeholder={`What ${of} should know`}
        maxLength={MAX}
        value={note}
        disabled={disabled}
        onChange={(e) => setNote(e.target.value)}
      />
      <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={onCancel}>
        Cancel
      </Button>
      <Button size="sm" disabled={disabled}>
        Give back
      </Button>
    </form>
  )
}

/** Says in a conversation that its bots wait because the caller has their control: closing the page does not give it back. */
export function InControl({ room }: { room: Room }) {
  const open = useSearchParams()[0].get('details')
  const pages = usePagesBeside(room).pages.filter((p) => p.page.beside === 'turns')
  return pages
    .filter((p, i) => pages.findIndex((x) => x.bot === p.bot) === i && !open?.startsWith(`bot/${p.bot}/`))
    .map((p) => <Held key={p.bot} beside={p} />)
}

function Held({ beside }: { beside: PageBeside }) {
  const turns = useBotTurns(beside.bot).data?.filter((t) => t.state !== 'bot') ?? []
  return turns.map((t) => (
    <div key={t.place} className="border-t px-4">
      <TurnBar bot={beside.bot} of={beside.of} turn={t}>
        <Button asChild size="sm" variant="outline">
          <Link to={`?details=${idOfPage(beside)}&place=${t.place}`}>Open</Link>
        </Button>
      </TurnBar>
    </div>
  ))
}
