import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { BotMachines } from '@/components/BotMachines'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { HandOverBot } from '@/components/HandOverBot'
import { MoveBot } from '@/components/MoveBot'
import { NewBot } from '@/components/NewBot'
import { Page } from '@/components/Page'
import { Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Menu } from '@/components/ui/menu'
import { useEveryone, useTeamAgents } from '@/lib/agents'
import { fetchBots, fetchServerBots, reassignBot, removeBot, turnOffBot, type ListedBot, type ServerBot } from '@/lib/api'
import { botsKey, serverBotsKey, stateOf, useRunners } from '@/lib/bots'
import { nameOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'

/** The bots of the server, for whoever administers it: which there are, and where they run. */
export function ServerBotsPage() {
  const agents = useTeamAgents()
  const bots = useQuery({ queryKey: serverBotsKey, queryFn: fetchServerBots })
  const runs = useQuery({ queryKey: botsKey, queryFn: fetchBots, refetchInterval: 10_000 })

  return (
    <div className="space-y-10">
      <Section
        title="Bots"
        about="They work by themselves and sign their own messages. Only administrators add them. The person in charge of each one configures it."
        actions={
          <Button asChild size="sm">
            <Link to="/admin/bots/new">New bot</Link>
          </Button>
        }
      >
        {(bots.isPending || runs.isPending) && (
          <p role="status" className="text-muted-foreground">
            Loading…
          </p>
        )}
        {bots.data?.length === 0 && <p className="text-muted-foreground">There are no bots yet.</p>}
        {!!bots.data?.length && runs.data && (
          <Rows label="Bots">
            {bots.data.map((b) => (
              <Entry
                key={b.id}
                bot={b}
                run={runs.data.find((r) => r.id === b.id)}
                online={!!agents.data?.find((a) => a.id === b.id)?.session?.online}
              />
            ))}
          </Rows>
        )}
        <FormError error={bots.error ?? runs.error} />
      </Section>
      <BotMachines bots={bots.data && runs.data?.filter((r) => r.kind === 'connector' || bots.data.some((b) => b.id === r.id))} />
    </div>
  )
}

function Entry({ bot, run, online }: { bot: ServerBot; run?: ListedBot; online: boolean }) {
  const { me } = useAuth()
  const client = useQueryClient()
  const people = useEveryone()
  const [asking, setAsking] = useState<'off' | 'person' | 'machine' | 'remove'>()
  const machines = useRunners().data ?? []
  // With one machine there is nothing to choose, and without a package Ahoy does not run it.
  const place = run && machines.length > 1 ? (machines.find((m) => m.id === run.runner_id)?.name ?? 'No machine chosen') : undefined
  const done = () => {
    setAsking(undefined)
    void client.invalidateQueries({ queryKey: ['rooms'] })
    return client.invalidateQueries({ queryKey: ['workspaces'] })
  }
  const off = useMutation({ mutationFn: () => turnOffBot(bot.id), onSuccess: done })
  const remove = useMutation({ mutationFn: () => removeBot(bot.id), onSuccess: done })
  const mine = bot.owner_id === me?.user.id
  const owner = people.data?.find((p) => p.id === bot.owner_id)
  const charge = bot.ownerless ? 'Nobody is in charge' : mine ? 'You are in charge' : owner && `${nameOf(owner)} is in charge`
  const name = bot.name || bot.handle
  const close = () => setAsking(undefined)
  return (
    <li aria-label={name} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
      <Avatar user={bot.owner_id} agent={bot.id} name={name} kind="agent" size={32} />
      <div className="min-w-0 flex-1 basis-52">
        <p className="truncate font-medium">
          {name} <span className="text-[13px] font-normal text-faint">@{bot.handle}</span>
        </p>
        <p className={cn('text-[13px] text-muted-foreground', bot.ownerless && 'text-attention')}>
          {[stateOf(run, online), place, charge].filter(Boolean).join(' · ')}
        </p>
      </div>
      {mine && (
        <Button asChild variant="outline" size="sm">
          <Link to={`/agents/${bot.id}/settings`} aria-label={`Settings of ${name}`}>
            Settings
          </Link>
        </Button>
      )}
      <Menu
        label={`More about ${name}`}
        items={[
          { label: 'Change who is in charge…', onSelect: () => setAsking('person') },
          ...(place ? [{ label: run?.runner_id ? 'Move to another machine…' : 'Choose its machine…', onSelect: () => setAsking('machine') }] : []),
          ...(run?.on ? [{ label: 'Turn off…', onSelect: () => setAsking('off') }] : []),
          { label: 'Remove…', danger: true, onSelect: () => setAsking('remove') },
        ]}
      />
      {asking === 'off' && (
        <ConfirmDialog title={`Turn off ${name}?`} action="Turn off" pending={off.isPending} error={off.error} onConfirm={() => off.mutate()} onClose={close}>
          It answers nobody until its person in charge turns it on again. Messages wait in its inbox, and it keeps its files.
        </ConfirmDialog>
      )}
      {asking === 'remove' && (
        <ConfirmDialog
          title={`Remove ${name}?`}
          action="Remove"
          danger
          pending={remove.isPending}
          error={remove.error}
          onConfirm={() => remove.mutate()}
          onClose={close}
        >
          It leaves every channel, and its files, its settings and its keys are deleted. What it said stays. This cannot be undone.
        </ConfirmDialog>
      )}
      {asking === 'machine' && run && <MoveBot run={run} machines={machines} onDone={done} onClose={close} />}
      {asking === 'person' && (
        <Dialog title={`Who is in charge of ${name}`} onClose={close}>
          <p>They configure it from then on. It leaves the channels they are not in, and nobody gets to read what it said in private.</p>
          <HandOverBot bot={bot} hand={(user) => reassignBot(bot.id, user)} onDone={done} />
        </Dialog>
      )}
    </li>
  )
}

/** Where a bot is made. */
export function NewBotPage() {
  const navigate = useNavigate()
  return (
    <Page title="New bot">
      <NewBot onDone={(id) => void navigate(`/agents/${id}/settings`)} />
      <p className="mt-4 text-[13px] text-muted-foreground">
        You are in charge of it: after this you fill in its settings and turn it on.{' '}
        <a
          href="https://github.com/ahoy-network/ahoy/blob/main/docs/integrations/bots.md#make-a-bot"
          target="_blank"
          rel="noreferrer"
          className="text-link underline underline-offset-2"
        >
          How to make a bot
        </a>
      </p>
    </Page>
  )
}
