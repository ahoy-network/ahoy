import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'

import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { moveBot, type BotRunner, type ListedBot } from '@/lib/api'
import { machineOption } from '@/lib/bots'

/** Chooses the machine where a bot or a connector runs, which deletes what it saved in the one it had. */
export function MoveBot({ run, machines, onDone, onClose }: { run: ListedBot; machines: BotRunner[]; onDone: () => unknown; onClose: () => void }) {
  const [to, setTo] = useState<string>()
  const move = useMutation({ mutationFn: (id: string) => moveBot(run.id, id), onSuccess: onDone })
  const from = machines.find((m) => m.id === run.runner_id)
  return (
    <Dialog
      title={from ? `Move ${run.name} to another machine` : `Where ${run.name} runs`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant={from ? 'destructive' : 'default'} disabled={!to || move.isPending} onClick={() => to && move.mutate(to)}>
            {from ? 'Delete its files and move it' : 'Choose'}
          </Button>
        </>
      }
    >
      <Field label="Machine">
        {(p) => (
          <Select {...p} value={to} placeholder="Choose a machine…" options={machines.filter((m) => m !== from).map(machineOption)} onChange={setTo} />
        )}
      </Field>
      {from && (
        <p>
          Its files are not copied. What it saved in {from.name}, such as {run.kind === 'connector' ? 'its data and the account it is linked to' : 'where it is signed in and what it remembers'}, is
          deleted, and this cannot be undone. Its settings stay.{run.kind === 'connector' && ' If it is linked to a phone, link it again.'}
        </p>
      )}
      {from?.state === 'silent' && <p>{from.name} does not answer, so its files are deleted there when it connects again.</p>}
      <FormError error={move.error} />
    </Dialog>
  )
}
