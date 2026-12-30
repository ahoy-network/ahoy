import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmDialog } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Menu } from '@/components/ui/menu'
import { addRunner, changeRunnerKey, removeRunner, renameRunner, type BotRunner, type ListedBot } from '@/lib/api'
import { sayMachine, useRunners } from '@/lib/bots'

/** Where the bots of the server, and its connectors with code, run. `bots` are those that Ahoy runs, once they are known. */
export function BotMachines({ bots }: { bots?: ListedBot[] }) {
  const machines = useRunners()
  const [adding, setAdding] = useState(false)
  const [issued, setIssued] = useState<BotRunner>()
  const add = (
    <Button size="sm" onClick={() => setAdding(true)}>
      Add a machine
    </Button>
  )
  return (
    <Section
      title="Where bots and connectors run"
      about="Computers with Linux and Docker, for the bots and for the connectors with code. Each runs on one of them. It is code that someone uploaded, so use computers with nothing else of value."
      actions={machines.data?.length ? add : undefined}
    >
      {issued?.secret && <Command key={issued.secret} name={issued.name} secret={issued.secret} />}
      {machines.data && (
        <Rows label="Machines">
          {machines.data.length === 0 && (
            <Row title="No machine yet" hint="Without one, no bot can be turned on, nor any connector with code.">
              {add}
            </Row>
          )}
          {machines.data.map((m) => (
            <Machine
              key={m.id}
              machine={m}
              bots={bots?.filter((b) => b.runner_id === m.id)}
              onKey={setIssued}
              onRemoved={() => setIssued((now) => (now?.id === m.id ? undefined : now))}
            />
          ))}
        </Rows>
      )}
      <FormError error={machines.error} />
      {adding && (
        <Naming
          title="Add a machine"
          action="Add"
          first={machines.data?.length ? '' : 'Machine'}
          save={addRunner}
          onSaved={setIssued}
          onClose={() => setAdding(false)}
        />
      )}
    </Section>
  )
}

function Machine({ machine: m, bots, onKey, onRemoved }: { machine: BotRunner; bots?: ListedBot[]; onKey: (m: BotRunner) => void; onRemoved: () => void }) {
  const client = useQueryClient()
  const [asking, setAsking] = useState<'name' | 'key' | 'remove'>()
  const close = () => setAsking(undefined)
  const settle = () => {
    close()
    return client.invalidateQueries({ queryKey: ['workspaces'] })
  }
  const key = useMutation({
    mutationFn: () => changeRunnerKey(m.id),
    onSuccess: (made) => {
      onKey(made)
      return settle()
    },
  })
  const remove = useMutation({
    mutationFn: () => removeRunner(m.id),
    onSuccess: () => {
      onRemoved()
      return settle()
    },
  })
  const ask = (what: 'name' | 'key' | 'remove') => () => {
    key.reset()
    remove.reset()
    setAsking(what)
  }
  const some = bots && count(bots)
  return (
    <Row title={m.name} hint={[m.state === 'online' && 'Connected', sayMachine(m), some].filter(Boolean).join(' · ')}>
      <Menu
        label={`More about ${m.name}`}
        disabled={key.isPending || remove.isPending}
        items={[
          { label: 'Rename…', onSelect: ask('name') },
          { label: 'Change its key…', onSelect: ask('key') },
          { label: 'Remove…', danger: true, onSelect: ask('remove') },
        ]}
      />
      {asking === 'name' && <Naming title={`Rename ${m.name}`} action="Rename" first={m.name} save={(name) => renameRunner(m.id, name)} onClose={close} />}
      {asking === 'key' && (
        <ConfirmDialog title={`Change the key of ${m.name}?`} action="Change its key" danger pending={key.isPending} error={key.error} onConfirm={() => key.mutate()} onClose={close}>
          The key it has stops working at once. The bots and connectors that are on go on, but nobody can turn them on, off or change them until you put the new key in the machine.
        </ConfirmDialog>
      )}
      {asking === 'remove' && (
        <ConfirmDialog title={`Remove ${m.name}?`} action="Remove" danger pending={remove.isPending} error={remove.error} onConfirm={() => remove.mutate()} onClose={close}>
          {bots?.length
            ? `These are turned off and answer nobody: ${bots.map((b) => b.name).join(', ')}. When they are turned on again they start without their files, also if you add this machine again. `
            : ''}
          Stop the runner and its containers in the machine yourself: Ahoy cannot do it from here, and what they saved stays there.
        </ConfirmDialog>
      )}
    </Row>
  )
}

/** How many of each there are, such as "2 bots, 1 connector". */
function count(programs: ListedBot[]): string {
  const some = (['bot', 'connector'] as const).flatMap((kind) => {
    const n = programs.filter((p) => p.kind === kind).length
    return n === 0 ? [] : [`${n} ${kind}${n === 1 ? '' : 's'}`]
  })
  return some.join(', ') || 'Nothing on it'
}

function Naming({
  title,
  action,
  first,
  save,
  onSaved,
  onClose,
}: {
  title: string
  action: string
  first: string
  save: (name: string) => Promise<BotRunner>
  onSaved?: (m: BotRunner) => void
  onClose: () => void
}) {
  const client = useQueryClient()
  const [name, setName] = useState(first)
  const saving = useMutation({
    mutationFn: () => save(name),
    onSuccess: (m) => {
      onSaved?.(m)
      onClose()
      return client.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
  return (
    <Dialog title={title} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          saving.mutate()
        }}
      >
        <Field label="Name" hint="So that you know which one it is.">
          {(p) => <Input {...p} required autoFocus maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />}
        </Field>
        <FormError error={saving.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={saving.isPending || !name.trim()}>
            {action}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

/** The only time the key is on screen. */
function Command({ name, secret }: { name: string; secret: string }) {
  const [copied, setCopied] = useState(false)
  const command = [
    'docker run -d --name ahoy-runner --restart unless-stopped --init',
    '--add-host host.docker.internal:host-gateway -v /var/run/docker.sock:/var/run/docker.sock',
    `-e AHOY_URL=${window.location.origin} -e AHOY_RUNNER_KEY=${secret} ghcr.io/ahoy-network/ahoy-runner:0`,
  ].join(' ')
  return (
    <div role="status" className="space-y-2 rounded-lg border border-primary p-3">
      <p className="text-sm font-medium">Run this on {name}, which only needs Docker. The key is only for that machine, and is not shown again.</p>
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
