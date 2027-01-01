import { useMutation, useQuery } from '@tanstack/react-query'
import { ExternalLink, RotateCw } from 'lucide-react'
import { useEffect, useId, useState } from 'react'

import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { fetchBotRun, openBotPage } from '@/lib/api'
import { openInTab, sendPass, type PageBeside } from '@/lib/botPages'
import { botRunKey } from '@/lib/bots'
import { reachPanel, SANDBOX } from '@/lib/panels'

/** A page of a bot, for its person in charge. Above it, always, whose it is: what is inside may look like anything. */
export function BotPageFrame({ beside: { bot, of, page } }: { beside: PageBeside }) {
  const [place, setPlace] = useState(1)
  const [again, setAgain] = useState(0)
  const run = useQuery({ queryKey: botRunKey(bot), queryFn: () => fetchBotRun(bot), refetchInterval: 15_000, retry: false })
  const up = !!run.data?.on && run.data.serving
  const tab = useMutation({ mutationFn: () => openInTab(bot, page.id, place) })
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div className="flex min-h-10 shrink-0 items-center gap-1 border-b pr-2 pl-5 text-[13px] text-muted-foreground">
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
        <Button variant="ghost" size="icon" aria-label={`Open ${page.name} in another tab`} disabled={!up || tab.isPending} onClick={() => tab.mutate()}>
          <ExternalLink aria-hidden />
        </Button>
      </div>
      {tab.error && (
        <div className="px-5 pt-3">
          <FormError error={tab.error} />
        </div>
      )}
      {up ? (
        <Inside key={`${place} ${again}`} bot={bot} page={page.id} name={page.name} place={place} address={page.addresses[place - 1]!} />
      ) : (
        <p role="status" className="p-5 text-sm text-muted-foreground">
          {run.error ? run.error.message : run.data ? `${of} is off or starting. ${page.name} opens by itself when it is on.` : 'Opening…'}
        </p>
      )}
    </div>
  )
}

function Inside({ bot, page, name, place, address }: { bot: string; page: string; name: string; place: number; address: string }) {
  const target = `ahoy-beside-${useId()}`
  const [state, setState] = useState<'asking' | 'late' | 'sent' | 'loaded'>('asking')
  const [error, setError] = useState<Error>()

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
    <>
      {state !== 'loaded' && (
        <p role="status" className="absolute inset-x-0 top-10 p-5 text-sm text-muted-foreground">
          {state === 'late' ? `${name} does not answer yet. The first time, it may take a minute or two. It opens by itself when it is ready.` : 'Opening…'}
        </p>
      )}
      <iframe
        name={target}
        title={name}
        // The empty one that it starts with loads too.
        onLoad={() => setState((now) => (now === 'sent' ? 'loaded' : now))}
        sandbox={SANDBOX}
        // No `referrerPolicy`: with `no-referrer`, Safari says of a form inside that it comes from nowhere, and it is refused.
        allow="clipboard-write; fullscreen"
        className="relative min-h-0 w-full flex-1 border-0"
      />
    </>
  )
}
