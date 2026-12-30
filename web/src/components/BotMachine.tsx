import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Menu } from '@/components/ui/menu'
import { addRunner, fetchRunner, removeRunner, type BotRunner } from '@/lib/api'
import { runnerKey } from '@/lib/bots'

/** Where the bots of the server run. */
export function BotMachine() {
  const client = useQueryClient()
  const [asking, setAsking] = useState<'key' | 'remove'>()
  const runner = useQuery({ queryKey: runnerKey, queryFn: fetchRunner, refetchInterval: 10_000 })
  const add = useMutation({
    mutationFn: () => addRunner('Machine'),
    onSuccess: () => {
      setAsking(undefined)
      return client.invalidateQueries({ queryKey: runnerKey })
    },
  })
  const remove = useMutation({
    mutationFn: removeRunner,
    onSuccess: () => {
      add.reset()
      setAsking(undefined)
      return client.invalidateQueries({ queryKey: runnerKey })
    },
  })
  const busy = add.isPending || remove.isPending
  const ask = (what: 'key' | 'remove') => () => {
    add.reset()
    remove.reset()
    setAsking(what)
  }
  return (
    <Section
      title="Machine"
      about="The computer where every bot of this server runs: Linux, with Docker. A bot is code that someone uploaded, so use one with nothing else of value."
    >
      {add.data?.secret && <Command secret={add.data.secret} />}
      {runner.data && (
        <Rows label="Machine">
          {runner.data.state === 'none' ? (
            <Row title="No machine yet" hint="Without one, no bot can be turned on.">
              <Button size="sm" disabled={busy} onClick={() => add.mutate()}>
                Add a machine
              </Button>
            </Row>
          ) : (
            <Row title={TITLE[runner.data.state]} hint={saysOf(runner.data)}>
              <Menu
                label="More about the machine"
                disabled={busy}
                items={[
                  { label: 'Change its key…', onSelect: ask('key') },
                  { label: 'Remove…', danger: true, onSelect: ask('remove') },
                ]}
              />
            </Row>
          )}
        </Rows>
      )}
      <FormError error={runner.error ?? (asking ? null : add.error)} />
      {asking === 'key' && (
        <ConfirmDialog title="Change the key of the machine?" action="Change its key" danger pending={busy} error={add.error} onConfirm={() => add.mutate()} onClose={() => setAsking(undefined)}>
          The key it has stops working at once. The bots that are on go on, but nobody can turn them on, off or change them until you put the new key in the machine.
        </ConfirmDialog>
      )}
      {asking === 'remove' && (
        <ConfirmDialog title="Remove the machine?" action="Remove" danger pending={busy} error={remove.error} onConfirm={() => remove.mutate()} onClose={() => setAsking(undefined)}>
          Its bots go on there until you stop them in the machine itself, and nobody can manage them from Ahoy.
        </ConfirmDialog>
      )}
    </Section>
  )
}

const TITLE = { online: 'Connected', silent: 'Not connected' }

function saysOf(r: BotRunner): string {
  if (r.state === 'silent') return r.seen_at ? `It does not answer since ${new Date(r.seen_at).toLocaleString()}. Its bots may go on.` : 'Waiting for it to connect.'
  return `${((r.memory_mb ?? 0) / 1024).toFixed(1)} GB of memory · ${r.cpus} CPUs`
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
