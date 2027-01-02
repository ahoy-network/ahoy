import { useMutation, useQuery } from '@tanstack/react-query'
import { ExternalLink, RotateCw } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'

import { TurnBar } from '@/components/conversation/Turns'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { fetchBotRun, openBotPage } from '@/lib/api'
import { openInTab, sendPass, type PageBeside } from '@/lib/botPages'
import { botRunKey } from '@/lib/bots'
import { useNarrow } from '@/lib/media'
import { reachPanel, SANDBOX } from '@/lib/panels'
import { useBotTurns } from '@/lib/turns'
import { cn } from '@/lib/utils'

/** A page of a bot, for its person in charge. Above it, always, whose it is: what is inside may look like anything. */
export function BotPageFrame({ beside: { bot, of, page } }: { beside: PageBeside }) {
  const asked = Number(useSearchParams()[0].get('place'))
  const [chosen, setPlace] = useState<number>()
  const [again, setAgain] = useState(0)
  const byTurns = page.beside === 'turns'
  const turns = useBotTurns(bot, byTurns)
  // The one that was asked for or, without that, the one that the caller has.
  const wanted = chosen ?? (asked || turns.data?.find((t) => t.state !== 'bot')?.place || 1)
  const place = page.addresses[wanted - 1] ? wanted : 1
  const turn = turns.data?.find((t) => t.place === place)
  const run = useQuery({ queryKey: botRunKey(bot), queryFn: () => fetchBotRun(bot), refetchInterval: 15_000, retry: false })
  const up = !!run.data?.on && run.data.serving
  // In a phone, what one uses takes the whole screen.
  const full = useNarrow() && byTurns && up && turn?.state === 'taken'
  const tab = useMutation({ mutationFn: () => openInTab(bot, page.id, place) })
  return (
    <div data-full={full || undefined} className="relative flex min-h-0 flex-1 flex-col">
      <div className={cn('flex min-h-10 shrink-0 items-center gap-1 border-b pr-2 pl-5 text-[13px] text-muted-foreground', full && 'hidden')}>
        <p className="min-w-0 flex-1 truncate">By {of}, not by Ahoy. Only for you</p>
        {page.addresses.length > 1 && (
          <Select
            aria-label="Environment"
            className="w-36"
            value={place}
            options={page.addresses.map((_, i) => ({ value: i + 1, label: `Environment ${i + 1}` }))}
            onChange={setPlace}
          />
        )}
        <Button variant="ghost" size="icon" aria-label={`Load ${page.name} again`} disabled={!up} onClick={() => setAgain(again + 1)}>
          <RotateCw aria-hidden />
        </Button>
        {/* By turns it opens only here: in a tab nothing would say whose turn it is. */}
        {!byTurns && (
          <Button variant="ghost" size="icon" aria-label={`Open ${page.name} in another tab`} disabled={!up || tab.isPending} onClick={() => tab.mutate()}>
            <ExternalLink aria-hidden />
          </Button>
        )}
      </div>
      {byTurns && (turn || turns.error) && (
        <div className={cn('shrink-0 border-b pr-2', full ? 'pl-1' : 'pl-5')}>
          {turn ? <TurnBar key={place} bot={bot} of={of} turn={turn} disabled={!up} slim={full} /> : <FormError error={turns.error} />}
        </div>
      )}
      {tab.error && (
        <div className="px-5 pt-3">
          <FormError error={tab.error} />
        </div>
      )}
      {up ? (
        <Inside
          key={`${place} ${again}`}
          bot={bot}
          page={page.id}
          name={page.name}
          place={place}
          address={page.addresses[place - 1]!}
          turn={!byTurns ? undefined : turn?.state === 'taken' ? 'mine' : 'bot'}
        />
      ) : (
        <p role="status" className="p-5 text-sm text-muted-foreground">
          {run.error ? run.error.message : run.data ? `${of} is off or starting. ${page.name} opens by itself when it is on.` : 'Opening…'}
        </p>
      )}
    </div>
  )
}

interface InsideProps {
  bot: string
  page: string
  name: string
  place: number
  address: string
  /** Whose turn it is, when it is used by turns. In that of the bot it is only to look at: a cover takes the clicks and the keys. */
  turn?: 'mine' | 'bot'
}

function Inside({ bot, page, name, place, address, turn }: InsideProps) {
  const covered = turn === 'bot'
  const target = `ahoy-beside-${useId()}`
  const frame = useRef<HTMLIFrameElement>(null)
  const [state, setState] = useState<'asking' | 'late' | 'sent' | 'loaded'>('asking')
  const [error, setError] = useState<Error>()

  // What had the keys inside goes on having them under the cover.
  useEffect(() => {
    if (covered && document.activeElement === frame.current) frame.current?.blur()
  }, [covered])

  // The page may look another way while it is of its person, as the browser of a bot in a phone.
  useEffect(() => {
    if (!turn) return
    const say = () => frame.current?.contentWindow?.postMessage({ type: 'ahoy:turn', mine: turn === 'mine' }, new URL(address).origin)
    const hear = (e: MessageEvent) => {
      if (e.source === frame.current?.contentWindow && (e.data as { type?: unknown } | null)?.type === 'ahoy:ready') say()
    }
    if (state === 'loaded') say()
    window.addEventListener('message', hear)
    return () => window.removeEventListener('message', hear)
  }, [turn, address, state])

  useEffect(() => {
    let gone = false
    let timer: ReturnType<typeof setTimeout>
    const enter = async () => {
      try {
        // A new address may have no certificate until somebody asks for it, and a frame does not tell that it failed.
        const reached = await reachPanel(address).catch(() => false)
        if (gone) return
        if (!reached) {
          setState('late')
          timer = setTimeout(() => void enter(), 3000)
          return
        }
        const at = await openBotPage(bot, page, place)
        if (gone) return
        setState('sent')
        sendPass(target, at)
      } catch (err) {
        if (!gone) setError(err as Error)
      }
    }
    void enter()
    return () => {
      gone = true
      clearTimeout(timer)
    }
  }, [bot, page, place, address, target])

  if (error) {
    return (
      <div className="p-5">
        <FormError error={error} />
      </div>
    )
  }
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      {state !== 'loaded' && (
        <p role="status" className="absolute inset-x-0 top-0 p-5 text-sm text-muted-foreground">
          {state === 'late' ? `${name} does not answer yet. The first time, it may take a minute or two. It opens by itself when it is ready.` : 'Opening…'}
        </p>
      )}
      <iframe
        ref={frame}
        name={target}
        title={name}
        inert={covered}
        // The empty one that it starts with loads too.
        onLoad={() => setState((now) => (now === 'sent' ? 'loaded' : now))}
        sandbox={SANDBOX}
        // No `referrerPolicy`: with `no-referrer`, Safari says of a form inside that it comes from nowhere, and it is refused.
        allow="clipboard-write; fullscreen"
        className="relative min-h-0 w-full flex-1 border-0"
      />
      {covered && <div aria-hidden data-testid="cover" className="absolute inset-0 cursor-not-allowed touch-none" />}
    </div>
  )
}
