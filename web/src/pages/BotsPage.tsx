import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, Outlet, useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { HandOverBot } from '@/components/HandOverBot'
import { MessageButton } from '@/components/MessageButton'
import { NewBot } from '@/components/NewBot'
import { Page } from '@/components/Page'
import { Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Tabs } from '@/components/Tabs'
import { Button } from '@/components/ui/button'
import { Menu } from '@/components/ui/menu'
import { useEveryone, useTeamAgents } from '@/lib/agents'
import { fetchBots, fetchOwnerlessBots, fetchRunner, transferOwnerlessBot, turnOffBot, type ListedBot, type TeamAgent } from '@/lib/api'
import { botsKey, ownerlessBotsKey, runnerKey, stateOf } from '@/lib/bots'
import { Permission } from '@/lib/permissions'
import { nameOf } from '@/lib/rooms'

/** The bots of the server and, for whoever administers it, where they run. */
export function BotsLayout() {
  const { can } = useAuth()
  const admin = can(Permission.AdminAccess)
  return (
    <Page
      title="Bots"
      tabs={
        admin && (
          <Tabs
            label="Bots"
            tabs={[
              { to: '/bots', label: 'All bots' },
              { to: '/bots/machine', label: 'Machine' },
            ]}
          />
        )
      }
      actions={
        admin && (
          <Button asChild size="sm">
            <Link to="/bots/new">New bot</Link>
          </Button>
        )
      }
    >
      <Outlet />
    </Page>
  )
}

/** A bot the caller may find, one they administer, or both. */
interface Bot {
  id: string
  name: string
  owner: string
  agent?: TeamAgent
  run?: ListedBot
}

export function BotsPage() {
  const admin = useAuth().can(Permission.AdminAccess)
  const agents = useTeamAgents()
  const runs = useQuery({ queryKey: botsKey, queryFn: fetchBots, refetchInterval: 10_000, enabled: admin })
  const ownerless = useQuery({ queryKey: ownerlessBotsKey, queryFn: fetchOwnerlessBots, enabled: admin })

  const alone = new Set(ownerless.data?.map((b) => b.id))
  const bots = new Map<string, Bot>()
  for (const a of agents.data ?? []) if (a.bot) bots.set(a.id, { id: a.id, name: a.name || a.handle, owner: a.owner_id, agent: a })
  for (const r of runs.data ?? []) bots.set(r.id, { id: r.id, name: r.name, owner: r.owner_id, ...bots.get(r.id), run: r })
  const shown = [...bots.values()]
    .filter((b) => !alone.has(b.id))
    .sort((a, b) => Number(!!b.agent?.mine) - Number(!!a.agent?.mine) || a.name.localeCompare(b.name))

  return (
    <div className="space-y-10">
      <div className="space-y-4">
        <p className="text-muted-foreground">A bot works by itself and signs its own messages. Write to it, or add it to a channel. One person is in charge of each.</p>
        {admin && <NoMachine />}
        {agents.isPending && (
          <p role="status" className="text-muted-foreground">
            Loading…
          </p>
        )}
        {agents.data && shown.length === 0 && <p className="text-muted-foreground">There are no bots yet.</p>}
        {shown.length > 0 && (
          <Rows label="Bots">
            {shown.map((b) => (
              <Entry key={b.id} bot={b} admin={admin} />
            ))}
          </Rows>
        )}
        <FormError error={agents.error ?? runs.error ?? ownerless.error} />
      </div>
      {!!ownerless.data?.length && <Ownerless bots={ownerless.data} />}
    </div>
  )
}

/** Without a machine that answers, turning on a bot does nothing. */
function NoMachine() {
  const state = useQuery({ queryKey: runnerKey, queryFn: fetchRunner, refetchInterval: 10_000 }).data?.state
  if (!state || state === 'online') return null
  return (
    <p role="status" className="rounded-lg bg-attention-soft px-4 py-3 text-attention">
      {state === 'none' ? 'No bot can be turned on yet: they need a machine to run on.' : 'The machine where bots run does not answer.'}{' '}
      <Link to="/bots/machine" className="underline underline-offset-2">
        {state === 'none' ? 'Add a machine' : 'See the machine'}
      </Link>
    </p>
  )
}

function Entry({ bot, admin }: { bot: Bot; admin: boolean }) {
  const client = useQueryClient()
  const people = useEveryone()
  const [asking, setAsking] = useState(false)
  const off = useMutation({
    mutationFn: () => turnOffBot(bot.id),
    onSuccess: () => {
      setAsking(false)
      return client.invalidateQueries({ queryKey: botsKey })
    },
  })
  const { agent, run } = bot
  const owner = people.data?.find((p) => p.id === bot.owner)
  const charge = agent?.mine ? 'You are in charge' : owner && `${nameOf(owner)} is in charge`
  return (
    <li aria-label={bot.name} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
      <Avatar user={bot.owner} agent={bot.id} name={bot.name} kind="agent" size={32} />
      <div className="min-w-0 flex-1 basis-52">
        <p className="truncate font-medium">
          {agent?.mine ? (
            <Link to={`/agents/${bot.id}/settings`} className="underline-offset-4 hover:underline">
              {bot.name}
            </Link>
          ) : (
            bot.name
          )}{' '}
          {agent && <span className="text-[13px] font-normal text-faint">@{agent.handle}</span>}
        </p>
        {agent?.description && <p className="truncate text-[13px] text-muted-foreground">{agent.description}</p>}
        <p className="text-[13px] text-muted-foreground">{[stateOf(run, !!agent?.session?.online), charge].filter(Boolean).join(' · ')}</p>
      </div>
      {agent && (
        <div className="flex items-center gap-2">
          {agent.mine && (
            <Button asChild variant="outline" size="sm">
              <Link to={`/agents/${bot.id}/settings`} aria-label={`Settings of ${bot.name}`}>
                Settings
              </Link>
            </Button>
          )}
          <MessageButton to={{ workspace_id: bot.id }} name={bot.name} />
        </div>
      )}
      {admin && <Menu label={`More about ${bot.name}`} items={run?.on ? [{ label: 'Turn off…', danger: true, onSelect: () => setAsking(true) }] : []} />}
      {asking && (
        <ConfirmDialog title={`Turn off ${bot.name}?`} action="Turn off" pending={off.isPending} error={off.error} onConfirm={() => off.mutate()} onClose={() => setAsking(false)}>
          It answers nobody until its person in charge turns it on again. Messages wait in its inbox, and it keeps its files.
        </ConfirmDialog>
      )}
    </li>
  )
}

function Ownerless({ bots }: { bots: Awaited<ReturnType<typeof fetchOwnerlessBots>> }) {
  const client = useQueryClient()
  return (
    <Section
      title="Bots without a person in charge"
      about="Whoever was in charge left the server. Give each bot to someone in it. Its keys stop working, and what you do is recorded."
    >
      <ul aria-label="Bots without a person in charge" className="divide-y rounded-lg border">
        {bots.map((b) => (
          <li key={b.id} className="space-y-3 px-4 py-3">
            <p className="font-medium">
              {b.name || b.handle} <span className="font-normal text-muted-foreground">@{b.handle}</span>
            </p>
            <HandOverBot
              bot={b}
              hand={(user) => transferOwnerlessBot(b.id, user)}
              onDone={() => client.invalidateQueries({ queryKey: ['workspaces'] })}
            />
          </li>
        ))}
      </ul>
    </Section>
  )
}

/** Where a bot is made, from its zip. */
export function NewBotPage() {
  const navigate = useNavigate()
  return (
    <Page title="New bot">
      <NewBot onDone={(id) => void navigate(`/agents/${id}/settings`)} />
      <p className="mt-4 text-[13px] text-muted-foreground">
        After this you fill in its settings and turn it on.{' '}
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
