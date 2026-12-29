import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { CodeBlock } from '@/components/CodeBlock'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { PackageButton } from '@/components/PackageButton'
import { Switch } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { ApiError, configureBot, fetchBotManifest, fetchBotSetup, installPackage, type BotNumber, type BotSetting, type BotSetup as Setup } from '@/lib/api'
import { botRunKey, botSetupKey } from '@/lib/bots'
import { Permission } from '@/lib/permissions'

/** What the package of a bot lets the person in charge configure. Ahoy knows nothing else of the bot. */
export function BotSetup({ bot }: { bot: string }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const key = botSetupKey(bot)
  const setup = useQuery({ queryKey: key, queryFn: () => fetchBotSetup(bot) })
  const keep = (s: Setup) => {
    client.setQueryData(key, s)
    void client.invalidateQueries({ queryKey: botRunKey(bot) })
  }
  const [reading, setReading] = useState(false)
  const none = setup.error instanceof ApiError && setup.error.status === 404
  const upload = can(Permission.AdminAccess) && (
    <PackageButton label={none ? 'Upload a zip' : 'Upload a new version'} onReady={async (p) => keep(await installPackage(bot, p.id))} />
  )

  if (none) {
    return (
      upload && (
        <Section title="Configuration" about="Upload the zip of this bot to configure it here.">
          {upload}
        </Section>
      )
    )
  }
  return (
    <Section title="Configuration" about={setup.data?.about || 'What this bot lets you change.'}>
      {setup.data ? <Form bot={bot} setup={setup.data} canWrite={can(Permission.WorkspaceWrite)} onSaved={keep} /> : <FormError error={setup.error} />}
      {setup.data && (
        <div className="flex flex-wrap items-start gap-2">
          <Button variant="outline" size="sm" onClick={() => setReading(true)}>
            See bot.yaml
          </Button>
          {upload}
        </div>
      )}
      {setup.data && reading && <Manifest bot={bot} version={setup.data.updated_at} onClose={() => setReading(false)} />}
    </Section>
  )
}

/** The bot.yaml of the bot, to read. */
function Manifest({ bot, version, onClose }: { bot: string; version: string; onClose: () => void }) {
  const manifest = useQuery({ queryKey: [...botSetupKey(bot), 'manifest', version], queryFn: () => fetchBotManifest(bot) })
  return (
    <Dialog title="bot.yaml" wide onClose={onClose}>
      <p className="text-muted-foreground">
        As it was uploaded. It says what can be configured and how the bot starts; what you chose since then is in its settings. To change it, upload a new version.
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

function Form({ bot, setup, canWrite, onSaved }: { bot: string; setup: Setup; canWrite: boolean; onSaved: (s: Setup) => void }) {
  const [values, setValues] = useState<Record<string, string | null>>({})
  const [scale, setScale] = useState<{ conversations?: string; environments?: string }>({})
  const save = useMutation({
    mutationFn: () =>
      configureBot(bot, {
        // Another version may have come meanwhile, without some of them.
        values: Object.fromEntries(Object.entries(values).filter(([id]) => setup.settings.some((s) => s.id === id))),
        ...(scale.conversations !== undefined && { conversations: Number(scale.conversations) }),
        ...(scale.environments !== undefined && { environments: Number(scale.environments) }),
      }),
    onSuccess: (s) => {
      setValues({})
      setScale({})
      onSaved(s)
    },
  })
  const changed = Object.keys(values).length + Object.keys(scale).length > 0

  return (
    <form
      aria-label="Configuration"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <fieldset disabled={!canWrite || save.isPending} className="space-y-4">
        {setup.settings.map((s) => (
          <Setting
            key={s.id}
            setting={s}
            missing={setup.missing.includes(s.id) && !values[s.id]}
            draft={values[s.id]}
            onChange={(v) =>
              setValues((now) => {
                const rest = Object.fromEntries(Object.entries(now).filter(([id]) => id !== s.id))
                return v === undefined || (s.type !== 'secret' && v === s.value) ? rest : { ...rest, [s.id]: v }
              })
            }
          />
        ))}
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

/** One setting. `draft` is what was written and not saved: null goes back to the package, and nothing means untouched. */
function Setting({
  setting: s,
  missing,
  draft,
  onChange,
}: {
  setting: BotSetting
  missing: boolean
  draft: string | null | undefined
  onChange: (value: string | null | undefined) => void
}) {
  const secret = s.type === 'secret'
  const value = draft === undefined ? s.value : (draft ?? s.default)
  const hints = [s.hint, missing && 'The bot needs this to work.', secret && s.chosen && draft === undefined && 'Saved. It is not shown again.']
  const undo = s.chosen && draft === undefined
  return (
    <div className="space-y-1.5">
      <Field label={s.name} hint={hints.filter(Boolean).join(' ') || undefined}>
        {(p) => {
          if (s.type === 'boolean') {
            return (
              <div>
                <Switch label={s.name} checked={value === 'true'} onChange={(on) => onChange(String(on))} />
              </div>
            )
          }
          if (s.type === 'select') {
            return (
              <Select
                {...p}
                className="w-full"
                value={value}
                placeholder="Choose…"
                options={(s.options ?? []).map((o) => ({ value: o.value, label: o.name }))}
                onChange={onChange}
              />
            )
          }
          if (s.multiline) {
            return <Textarea {...p} rows={Math.min(16, Math.max(5, value.split('\n').length + 1))} value={value} onChange={(e) => onChange(e.target.value)} />
          }
          return (
            <Input
              {...p}
              type={secret ? 'password' : s.type}
              autoComplete={secret ? 'new-password' : 'off'}
              spellCheck={false}
              {...(s.type === 'number' && { min: s.min, max: s.max, step: 'any' })}
              placeholder={secret && s.chosen && draft !== null ? '••••••••' : undefined}
              value={secret ? (draft ?? '') : value}
              // An empty secret is one nobody wrote.
              onChange={(e) => onChange(secret && e.target.value === '' ? undefined : e.target.value)}
            />
          )
        }}
      </Field>
      {undo && (
        <Button type="button" variant="ghost" size="sm" aria-label={`${secret ? 'Remove' : 'Use the default'}: ${s.name}`} onClick={() => onChange(null)}>
          {secret ? 'Remove' : 'Use the default'}
        </Button>
      )}
    </div>
  )
}
