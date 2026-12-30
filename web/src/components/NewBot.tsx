import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'

import { Field, FormError } from '@/components/Field'
import { PackageButton } from '@/components/PackageButton'
import { Row, Rows } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { createBot, installPackage, moveBot, type BotPackage } from '@/lib/api'
import { machineOption, useRunners } from '@/lib/bots'
import { slugify } from '@/lib/slug'

/** Makes a bot from its zip, or one that runs somewhere else. */
export function NewBot({ onDone }: { onDone: (id: string) => void }) {
  const [pack, setPack] = useState<BotPackage | 'none'>()
  if (pack) return <Named pack={pack === 'none' ? undefined : pack} onDone={onDone} onCancel={() => setPack(undefined)} />
  return (
    <Rows label="Bot">
      <Row title="Upload a bot" hint="A zip with its Dockerfile and its bot.yaml, which says what you can configure. Only upload bots you trust.">
        <PackageButton label="Choose a zip" onReady={setPack} />
      </Row>
      <Row title="Run it yourself" hint="For a bot that runs in a container of yours. It connects with a key, which you make in its settings.">
        <Button variant="outline" size="sm" onClick={() => setPack('none')}>
          Create without a zip
        </Button>
      </Row>
    </Rows>
  )
}

function Named({ pack, onDone, onCancel }: { pack?: BotPackage; onDone: (id: string) => void; onCancel: () => void }) {
  const client = useQueryClient()
  const made = useRef<string>(undefined) // so that trying again does not make another
  const [name, setName] = useState(pack?.name ?? '')
  const [handle, setHandle] = useState<string>() // until written by hand, it follows the name
  const [place, setPlace] = useState<string>()
  const machines = useRunners().data ?? []
  const choosing = !!pack && machines.length > 1 // with one, that is where it runs
  const create = useMutation({
    mutationFn: async () => {
      made.current ??= (await createBot({ handle: handle ?? slugify(name), name, description: pack?.about ?? '', visibility: 'team' })).id
      if (pack) await installPackage(made.current, pack.id)
      if (choosing && place) await moveBot(made.current, place)
      return made.current
    },
    onSuccess: async (id) => {
      await client.invalidateQueries({ queryKey: ['workspaces'] })
      onDone(id)
    },
  })
  return (
    <form
      aria-label="Bot"
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate()
      }}
    >
      {pack?.about && <p className="text-muted-foreground">{pack.about}</p>}
      <Field label="Name">
        {(p) => <Input {...p} required autoFocus maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />}
      </Field>
      <Field label="Handle" hint="How others mention this bot. Nobody else in the server may have it, and it cannot be changed later.">
        {(p) => (
          <Input
            {...p}
            required
            maxLength={40}
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            value={handle ?? slugify(name)}
            onChange={(e) => setHandle(e.target.value)}
          />
        )}
      </Field>
      {choosing && (
        <Field label="Machine" hint="Where it runs. If you change it later, it starts there without its files.">
          {(p) => <Select {...p} value={place} placeholder="Choose a machine…" options={machines.map(machineOption)} onChange={setPlace} />}
        </Field>
      )}
      <FormError error={create.error} />
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" disabled={create.isPending} onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={create.isPending || (choosing && !place)}>
          Create bot
        </Button>
      </div>
    </form>
  )
}
