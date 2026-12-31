import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { Field, FormError } from '@/components/Field'
import { MachineKey } from '@/components/MachineKey'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { addRunner, type BotRunner } from '@/lib/api'
import { machineOption, runnersKey, sayMachine, useRunners } from '@/lib/bots'

/**
 * Where a new bot or connector is going to run. With one machine there is nothing to choose, and without any the first
 * one is added here. It has a form of its own, so it goes outside of the one it belongs to.
 */
export function MachineField({ value, onChange }: { value?: string; onChange: (id: string) => void }) {
  const machines = useRunners()
  const [added, setAdded] = useState<BotRunner>()
  const [only, ...others] = machines.data ?? []
  return (
    <>
      {machines.data && !only && <First onAdded={setAdded} />}
      {only && others.length === 0 && (
        <div className="space-y-0.5">
          <p className="text-[13px] font-medium">Runs on {only.name}</p>
          <p className="text-[13px] text-muted-foreground">{sayMachine(only)}</p>
        </div>
      )}
      {only && others.length > 0 && (
        <Field label="Machine" hint="Where it runs. If you change it later, it starts there without its files.">
          {(p) => <Select {...p} value={value} placeholder="Choose a machine…" options={[only, ...others].map(machineOption)} onChange={onChange} />}
        </Field>
      )}
      {added?.secret && <MachineKey name={added.name} secret={added.secret} />}
      <FormError error={machines.error} />
    </>
  )
}

/** Adds the first machine of the server. */
function First({ onAdded }: { onAdded: (m: BotRunner) => void }) {
  const client = useQueryClient()
  const [name, setName] = useState('')
  const add = useMutation({
    mutationFn: () => addRunner(name),
    onSuccess: (m) => {
      onAdded(m)
      return client.invalidateQueries({ queryKey: runnersKey })
    },
  })
  return (
    <form
      aria-label="Add a machine"
      className="space-y-3 rounded-lg border p-3"
      onSubmit={(e) => {
        e.preventDefault()
        add.mutate()
      }}
    >
      <div className="space-y-0.5">
        <p className="font-medium">This server has no machine to run it</p>
        <p className="text-[13px] text-muted-foreground">
          Add one with Linux and Docker. You can also do it later, in Server settings, under Machines: until then it cannot be turned on.
        </p>
      </div>
      <Field label="Name of the machine" hint="So that you know which one it is.">
        {(p) => (
          <div className="flex gap-2">
            <Input {...p} required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
            <Button type="submit" variant="outline" disabled={add.isPending || !name.trim()}>
              Add machine
            </Button>
          </div>
        )}
      </Field>
      <FormError error={add.error} />
    </form>
  )
}
