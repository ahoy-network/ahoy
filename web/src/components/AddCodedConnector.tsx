import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { useNavigate } from 'react-router-dom'

import { ChannelField } from '@/components/ChannelField'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { PackageButton } from '@/components/PackageButton'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { createServerConnector, installPackage, moveBot, takeKnownConnector, type BotPackage, type KnownConnector } from '@/lib/api'
import { machineOption, useRunners } from '@/lib/bots'

/** Adds a connector that runs on a machine of the server: a `known` one, that comes with Ahoy, or from its zip. */
export function AddCodedConnector({ known, onBack, onClose }: { known?: KnownConnector; onBack: () => void; onClose: () => void }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const form = useId()
  // What is done already, so that trying again does not repeat it.
  const [made, setMade] = useState<string>()
  const [installed, setInstalled] = useState(false)
  const [pack, setPack] = useState<BotPackage>()
  const [name, setName] = useState(known?.name ?? '')
  const [channel, setChannel] = useState('')
  const [place, setPlace] = useState<string>()
  const machines = useRunners().data ?? []
  const choosing = machines.length > 1 // with one, that is where it runs
  const what = known ?? pack
  const create = useMutation({
    mutationFn: async () => {
      const id = made ?? (await createServerConnector(channel, { name, kind: 'app' })).id
      setMade(id)
      if (!installed) {
        const zip = known ? await takeKnownConnector(known.id) : pack
        if (zip) await installPackage(id, zip.id, 'connector')
      }
      setInstalled(true)
      if (choosing && place) await moveBot(id, place)
      return id
    },
    onSuccess: (id) => navigate(`/admin/connectors/${id}`),
    onSettled: () => {
      void client.invalidateQueries({ queryKey: ['admin', 'connectors'] })
      void client.invalidateQueries({ queryKey: ['workspaces', 'team'] })
    },
  })
  const take = (zip: BotPackage) => {
    if (zip.kind === 'bot') throw new Error('This zip is of a bot. Add it in Server settings, under Bots.')
    setPack(zip)
    setName((now) => now || (zip.name ?? ''))
  }
  return (
    <Dialog
      title={known ? `Add ${known.name}` : 'Upload a connector'}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" disabled={create.isPending} onClick={made ? onClose : onBack}>
            {made ? 'Close' : 'Back'}
          </Button>
          <Button type="submit" form={form} disabled={!what || !channel || create.isPending || (choosing && !place)}>
            {create.isPending ? 'Adding…' : 'Add'}
          </Button>
        </>
      }
    >
      {!what && (
        <>
          <p>
            A zip with its Dockerfile and its <code>connector.yaml</code>, which says what you can configure. It runs on a machine of this server, so only upload
            code you trust.{' '}
            <a
              href="https://github.com/ahoy-network/ahoy/blob/main/docs/integrations/connectors.md#with-code"
              target="_blank"
              rel="noreferrer"
              className="text-link underline-offset-4 hover:underline"
            >
              How to write one
            </a>
          </p>
          <PackageButton label="Choose a zip" onReady={take} />
        </>
      )}
      {what && (
        <form
          id={form}
          aria-label="Connector"
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate()
          }}
        >
          {what.about && <p className="text-muted-foreground">{what.about}</p>}
          <fieldset disabled={create.isPending || !!made} className="space-y-4">
            <Field label="Name" hint="What it brings is signed with it.">
              {(p) => <Input {...p} required autoFocus maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />}
            </Field>
            <ChannelField value={channel} onChange={setChannel} hint="Everyone in it reads what the connector brings." />
          </fieldset>
          {choosing && (
            <Field label="Machine" hint="Where it runs. If you change it later, it starts there without its files.">
              {(p) => <Select {...p} value={place} placeholder="Choose a machine…" options={machines.map(machineOption)} onChange={setPlace} />}
            </Field>
          )}
          <p className="text-[13px] text-muted-foreground">It starts off. After this you fill in its settings and turn it on.</p>
        </form>
      )}
      <FormError error={create.error} />
    </Dialog>
  )
}
