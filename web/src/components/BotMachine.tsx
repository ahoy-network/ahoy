import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { useEveryone } from '@/lib/agents'
import { addRunner, fetchBots, fetchRunner, removeRunner, turnOffBot, type BotRunner, type ListedBot } from '@/lib/api'
import { botsKey, runnerKey } from '@/lib/bots'
import { nameOf } from '@/lib/rooms'

/** Where the bots of the server run, and which are on. */
export function BotMachine() {
  const client = useQueryClient()
  const runner = useQuery({ queryKey: runnerKey, queryFn: fetchRunner, refetchInterval: 10_000 })
  const bots = useQuery({ queryKey: botsKey, queryFn: fetchBots, refetchInterval: 30_000 })
  const add = useMutation({ mutationFn: () => addRunner('Machine'), onSuccess: () => client.invalidateQueries({ queryKey: runnerKey }) })
  const remove = useMutation({
    mutationFn: removeRunner,
    onSuccess: () => {
      add.reset()
      return client.invalidateQueries({ queryKey: runnerKey })
    },
  })
  const busy = add.isPending || remove.isPending
  const there = runner.data && runner.data.state !== 'none'
  return (
    <Section title="Bots" about="Bots that someone uploads run on a Linux machine of yours with Docker. A bot is code: give it a machine without anything else of value.">
      {add.data?.secret && <Command secret={add.data.secret} />}
      {runner.data && (
        <Rows label="Bots">
          <Row title="Machine" hint={saysOf(runner.data)}>
            {there ? (
              <>
                <ConfirmButton label="New key" question="The key it has stops working. Go on?" disabled={busy} onConfirm={() => add.mutate()} />
                <ConfirmButton
                  danger
                  label="Remove"
                  question="Its bots go on there until you stop them, and nobody can manage them from here. Remove it?"
                  disabled={busy}
                  onConfirm={() => remove.mutate()}
                />
              </>
            ) : (
              <Button variant="outline" size="sm" disabled={busy} onClick={() => add.mutate()}>
                Add a machine
              </Button>
            )}
          </Row>
          {bots.data?.map((b) => <Entry key={b.id} bot={b} />)}
        </Rows>
      )}
      <FormError error={runner.error ?? bots.error ?? add.error ?? remove.error} />
    </Section>
  )
}

function saysOf(r: BotRunner): string {
  if (r.state === 'none') return 'There is none yet, so no bot can be turned on.'
  if (r.state === 'silent') return r.seen_at ? `It does not answer since ${new Date(r.seen_at).toLocaleString()}. Its bots may go on.` : 'Waiting for it to connect.'
  return `Connected · ${((r.memory_mb ?? 0) / 1024).toFixed(1)} GB of memory · ${r.cpus} CPUs`
}

/** The only time the key is on screen. */
function Command({ secret }: { secret: string }) {
  const [copied, setCopied] = useState(false)
  const command = [
    'docker run -d --name ahoy-runner --restart unless-stopped --init',
    '--add-host host.docker.internal:host-gateway -v /var/run/docker.sock:/var/run/docker.sock',
    `-e AHOY_URL=${window.location.origin} -e AHOY_RUNNER_KEY=${secret} ghcr.io/ahoy-network/ahoy-runner:0`,
  ].join(' ')
  return (
    <div role="status" className="space-y-2 rounded-lg border border-primary p-3">
      <p className="text-sm font-medium">Run this on the machine, which only needs Docker. The key is not shown again.</p>
      <code className="block rounded bg-muted p-2 text-sm break-all">{command}</code>
      <p className="text-[13px] text-muted-foreground">
        If it is the one where Ahoy runs with its Docker Compose, put <code>AHOY_RUNNER_KEY</code> in <code>deploy/.env</code> and run <code>make up</code> instead.
      </p>
      <Button size="sm" variant="outline" onClick={() => void navigator.clipboard.writeText(command).then(() => setCopied(true))}>
        {copied ? 'Copied' : 'Copy'}
      </Button>
    </div>
  )
}

function Entry({ bot }: { bot: ListedBot }) {
  const client = useQueryClient()
  const owner = useEveryone().data?.find((p) => p.id === bot.owner_id)
  const off = useMutation({ mutationFn: () => turnOffBot(bot.id), onSuccess: () => client.invalidateQueries({ queryKey: botsKey }) })
  const state = !bot.on ? 'Off' : bot.state === 'failed' ? 'It does not work' : bot.state === 'running' ? 'On' : 'Starting'
  return (
    <Row title={bot.name} hint={owner ? `${state} · ${nameOf(owner)} is in charge` : state}>
      {bot.on && <ConfirmButton label="Turn off" question={`Turn off ${bot.name}?`} disabled={off.isPending} onConfirm={() => off.mutate()} />}
      <FormError error={off.error} />
    </Row>
  )
}
