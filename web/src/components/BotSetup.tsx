import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { CodeBlock } from '@/components/CodeBlock'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { PackageButton } from '@/components/PackageButton'
import { Section } from '@/components/Section'
import { SettingField } from '@/components/SettingField'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ApiError, configureBot, fetchBotManifest, fetchBotSetup, installPackage, type BotNumber, type BotSetup as Setup, type ProgramKind } from '@/lib/api'
import { botRunKey, botSetupKey } from '@/lib/bots'
import { Permission } from '@/lib/permissions'
import { shownSettings } from '@/lib/settings'

/** What the package of a bot, or of a connector, lets the person in charge configure. Ahoy knows nothing else of it. */
export function BotSetup({ bot, kind = 'bot' }: { bot: string; kind?: ProgramKind }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const key = botSetupKey(bot)
  const setup = useQuery({ queryKey: key, queryFn: () => fetchBotSetup(bot, kind) })
  const keep = (s: Setup) => {
    client.setQueryData(key, s)
    void client.invalidateQueries({ queryKey: botRunKey(bot) })
  }
  const [reading, setReading] = useState(false)
  const none = setup.error instanceof ApiError && setup.error.status === 404
  const upload = can(Permission.AdminAccess) && (
    <PackageButton label={none ? 'Upload a zip' : 'Upload a new version'} onReady={async (p) => keep(await installPackage(bot, p.id, kind))} />
  )

  if (none) {
    return (
      upload && (
        <Section
          title="Configuration"
          about={kind === 'bot' ? 'Upload the zip of this bot to configure it here.' : 'Upload its zip to run it here. Its key then changes, and where it runs now stops working.'}
        >
          {upload}
        </Section>
      )
    )
  }
  return (
    <Section title="Configuration" about={setup.data?.about || `What this ${kind} lets you change.`}>
      {setup.data ? (
        <Form bot={bot} kind={kind} setup={setup.data} canWrite={kind === 'connector' || can(Permission.WorkspaceWrite)} onSaved={keep} />
      ) : (
        <FormError error={setup.error} />
      )}
      {setup.data && (
        <div className="flex flex-wrap items-start gap-2">
          <Button variant="outline" size="sm" onClick={() => setReading(true)}>
            See {kind}.yaml
          </Button>
          {upload}
        </div>
      )}
      {setup.data && reading && <Manifest bot={bot} kind={kind} version={setup.data.updated_at} onClose={() => setReading(false)} />}
    </Section>
  )
}

/** The bot.yaml or connector.yaml it came with, to read. */
function Manifest({ bot, kind, version, onClose }: { bot: string; kind: ProgramKind; version: string; onClose: () => void }) {
  const manifest = useQuery({ queryKey: [...botSetupKey(bot), 'manifest', version], queryFn: () => fetchBotManifest(bot, kind) })
  return (
    <Dialog title={`${kind}.yaml`} wide onClose={onClose}>
      <p className="text-muted-foreground">
        As it was uploaded. It says what can be configured and how the {kind} starts; what you chose since then is in its settings. To change it, upload a new version.
      </p>
      {manifest.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {manifest.data && <CodeBlock code={manifest.data.text} language="yaml" />}
      <FormError error={manifest.error} />
    </Dialog>
  )
}

function Form({ bot, kind, setup, canWrite, onSaved }: { bot: string; kind: ProgramKind; setup: Setup; canWrite: boolean; onSaved: (s: Setup) => void }) {
  const [values, setValues] = useState<Record<string, string | null>>({})
  const [scale, setScale] = useState<{ conversations?: string; environments?: string }>({})
  const save = useMutation({
    mutationFn: () =>
      configureBot(
        bot,
        {
          // Another version may have come meanwhile, without some of them.
          values: Object.fromEntries(Object.entries(values).filter(([id]) => setup.settings.some((s) => s.id === id))),
          ...(scale.conversations !== undefined && { conversations: Number(scale.conversations) }),
          ...(scale.environments !== undefined && { environments: Number(scale.environments) }),
        },
        kind,
      ),
    onSuccess: (s) => {
      setValues({})
      setScale({})
      onSaved(s)
    },
  })
  const changed = Object.keys(values).length + Object.keys(scale).length > 0
  if (kind === 'connector' && setup.settings.length === 0) return <p className="text-muted-foreground">There is nothing to configure before it starts.</p>

  return (
    <form
      aria-label="Configuration"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <fieldset disabled={!canWrite || save.isPending} className="space-y-4">
        {shownSettings(setup.settings, values).map((s) => (
          <SettingField
            key={s.id}
            setting={s}
            needs={setup.missing.includes(s.id) && !values[s.id] ? `The ${kind} needs this to work.` : undefined}
            draft={values[s.id]}
            onChange={(v) =>
              setValues((now) => {
                const rest = Object.fromEntries(Object.entries(now).filter(([id]) => id !== s.id))
                return v === undefined ? rest : { ...rest, [s.id]: v }
              })
            }
          />
        ))}
        {kind === 'bot' && (
          <>
            <Amount
              label="Conversations at once"
              hint="In each environment. The rest wait their turn."
              number={setup.conversations}
              draft={scale.conversations}
              onChange={(conversations) => setScale((now) => ({ ...now, conversations }))}
            />
            <Amount
              label="Environments"
              hint="Copies of the bot that run at the same time, each with its own files and memory."
              number={setup.environments}
              draft={scale.environments}
              onChange={(environments) => setScale((now) => ({ ...now, environments }))}
            />
          </>
        )}
        <FormError error={save.error} />
        {canWrite && (
          <Button type="submit" disabled={!changed}>
            {save.isPending ? 'Saving…' : 'Save'}
          </Button>
        )}
      </fieldset>
    </form>
  )
}

function Amount({ label, hint, number, draft, onChange }: { label: string; hint: string; number: BotNumber; draft?: string; onChange: (value: string) => void }) {
  return (
    <Field label={label} hint={`${hint} ${number.max === 1 ? 'This bot only allows one.' : `Up to ${number.max}.`}`}>
      {(p) => (
        <Input
          {...p}
          type="number"
          required
          min={1}
          max={number.max}
          disabled={number.max === 1}
          className="max-w-28"
          value={draft ?? number.value}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </Field>
  )
}
