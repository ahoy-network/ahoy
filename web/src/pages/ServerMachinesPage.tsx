import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Fragment, useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { MachineKey } from '@/components/MachineKey'
import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Menu } from '@/components/ui/menu'
import { addRunner, changeRunnerKey, fetchBots, removeRunner, renameRunner, type BotRunner, type ListedBot } from '@/lib/api'
import { botsKey, machineOf, sayMachine, useRunners } from '@/lib/bots'

/** The machines where the bots of the server, and its connectors with code, run, and what each one has. */
export function ServerMachinesPage() {
  const machines = useRunners()
  const programs = useQuery({ queryKey: botsKey, queryFn: fetchBots, refetchInterval: 10_000 })
  const [adding, setAdding] = useState(false)
  const [issued, setIssued] = useState<BotRunner>()
  const add = (
    <Button size="sm" onClick={() => setAdding(true)}>
      Add a machine
    </Button>
  )
  return (
    <Section
      title="Machines"
      about="Where the bots and the connectors with code run: each on one machine, with Linux and Docker. It is code that someone uploaded, so use machines with nothing else of value. The agents of people run on their own computers, not here."
      actions={machines.data?.length ? add : undefined}
    >
      {issued?.secret && <MachineKey key={issued.secret} name={issued.name} secret={issued.secret} />}
      {machines.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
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
              programs={programs.data?.filter((p) => machineOf(p, machines.data) === m)}
              onKey={setIssued}
              onRemoved={() => setIssued((now) => (now?.id === m.id ? undefined : now))}
            />
          ))}
        </Rows>
      )}
      <FormError error={machines.error ?? programs.error} />
      {adding && <Naming title="Add a machine" action="Add" first="" save={addRunner} onSaved={setIssued} onClose={() => setAdding(false)} />}
    </Section>
  )
}

/** `programs` are those that run on it, once they are known. */
function Machine({
  machine: m,
  programs,
  onKey,
  onRemoved,
}: {
  machine: BotRunner
  programs?: ListedBot[]
  onKey: (m: BotRunner) => void
  onRemoved: () => void
}) {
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
  // One that was never turned on has nothing there to lose.
  const settled = programs?.filter((p) => p.runner_id === m.id) ?? []
  return (
    <Row
      title={m.name}
      hint={
        <>
          <span className="block">{[m.state === 'online' && 'Connected', sayMachine(m)].filter(Boolean).join(' · ')}</span>
          {programs && <Has programs={programs} />}
        </>
      }
    >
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
          {settled.length > 0
            ? `These are turned off and answer nobody: ${settled.map((p) => p.name).join(', ')}. When they are turned on again they start without their files, also if you add this machine again. `
            : ''}
          Stop the runner and its containers in the machine yourself: Ahoy cannot do it from here, and what they saved stays there.
        </ConfirmDialog>
      )}
    </Row>
  )
}

/** What runs on a machine, each with a link to its page if the caller may open it. */
function Has({ programs }: { programs: ListedBot[] }) {
  const me = useAuth().me?.user.id
  if (programs.length === 0) return <span className="block">Nothing runs on it</span>
  return (['bot', 'connector'] as const).map((kind) => {
    const some = programs.filter((p) => p.kind === kind)
    if (some.length === 0) return null
    return (
      <span key={kind} className="block">
        {kind === 'bot' ? 'Bots: ' : 'Connectors: '}
        {some.map((p, i) => {
          const to = kind === 'connector' ? `/admin/connectors/${p.id}` : p.owner_id === me ? `/agents/${p.id}/settings` : undefined
          return (
            <Fragment key={p.id}>
              {i > 0 && ', '}
              {to ? (
                <Link to={to} className="text-link underline-offset-4 hover:underline">
                  {p.name}
                </Link>
              ) : (
                p.name
              )}
              {!p.on && ' (off)'}
            </Fragment>
          )
        })}
      </span>
    )
  })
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
