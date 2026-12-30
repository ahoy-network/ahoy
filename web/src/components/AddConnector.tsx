import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { AddCodedConnector } from '@/components/AddCodedConnector'
import { ChannelField } from '@/components/ChannelField'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Markdown } from '@/components/Markdown'
import { EventRows, RecipeText, TryRecipe } from '@/components/Recipes'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, type Option } from '@/components/ui/select'
import { createNoticeSource, createServerConnector, fetchRecipes, tryRecipe, type Recipe, type Room } from '@/lib/api'

/** Besides these, a recipe of Ahoy goes by its id. */
type What = 'hook' | 'app' | 'code' | 'own' | `recipe:${string}`

const KINDS: Option<What>[] = [
  { value: 'hook', label: 'Sends notices', hint: 'A monitor or a form writes here, in the words it chooses. It gets an address.' },
  {
    value: 'app',
    label: 'Talks with people',
    hint: 'A program brings what people outside write, and takes them your answers. You run it, and it gets a key.',
  },
  { value: 'code', label: 'With code', hint: 'The same, from a zip that runs on a machine of this server.' },
  { value: 'own', label: 'With a recipe of yours', hint: 'For a service that sends JSON in a form of its own.' },
]

/**
 * Adds a connector to a channel. Without one it asks which, and only then it offers those that talk with people:
 * that is for the settings of the server.
 */
export function AddConnector({ room, queryKey, onClose }: { room?: Room; queryKey: string[]; onClose: () => void }) {
  const client = useQueryClient()
  const form = useId()
  const [name, setName] = useState('')
  const [what, setWhat] = useState<What>(room ? 'hook' : 'app')
  const [channel, setChannel] = useState(room?.id ?? '')
  const [text, setText] = useState('')
  const [picked, setPicked] = useState<string[]>()
  const [theirKey, setTheirKey] = useState('')
  const recipes = useQuery({ queryKey: ['recipes'], queryFn: fetchRecipes, staleTime: Infinity })
  // One of yours is read by the server before anything is created.
  const read = useMutation({ mutationFn: () => tryRecipe(channel, { recipe_text: text }) })
  const known = recipes.data?.find((r) => what === `recipe:${r.id}`)
  const recipe: Recipe | undefined = known ?? (what === 'own' ? read.data?.recipe : undefined)
  const chosen = picked ?? recipe?.events.filter((e) => e.usual).map((e) => e.id) ?? []
  const options: Option<What>[] = [
    ...(recipes.data ?? []).map((r) => ({ value: `recipe:${r.id}` as const, label: r.name, hint: `${r.about}.` })),
    ...KINDS.filter((k) => !room || (k.value !== 'app' && k.value !== 'code')),
  ]
  const change = (next: What) => {
    const other = recipes.data?.find((r) => next === `recipe:${r.id}`)
    // The name of the service, unless another was written.
    if (!name || name === known?.name) setName(other?.name ?? '')
    setWhat(next)
    setPicked(undefined)
  }
  const create = useMutation({
    mutationFn: () =>
      (room ? createNoticeSource : createServerConnector)(channel, {
        name,
        kind: what === 'app' ? 'app' : 'hook',
        ...(recipe && {
          ...(known ? { recipe: known.id } : { recipe_text: text }),
          events: chosen,
          ...(theirKey.trim() && { signing_key: theirKey.trim() }),
        }),
      }),
    onSuccess: () => client.invalidateQueries({ queryKey }),
  })
  const made = create.data
  if (what === 'code') return <AddCodedConnector onBack={() => change('app')} onClose={onClose} />
  if (made?.key) {
    return (
      <Dialog title={`Key for ${made.name}`} onClose={onClose} actions={<Button onClick={onClose}>Done</Button>}>
        <p>
          Put it in the program that connects {made.name}. Copy it now: it is not shown again, and whoever has it can write here
          and read what you send outside.
        </p>
        <CopyLink url={made.key} label="Key" />
        <p className="text-[13px] text-muted-foreground">
          The program sends it to <code>{location.origin}/connect/v1</code>.{' '}
          <a
            href="https://github.com/ahoy-network/ahoy/blob/main/docs/integrations/connectors.md"
            target="_blank"
            rel="noreferrer"
            className="text-link underline-offset-4 hover:underline"
          >
            How to write one
          </a>
        </p>
      </Dialog>
    )
  }
  if (made && recipe) {
    return (
      <Dialog title={`Connect ${made.name}`} onClose={onClose} actions={<Button onClick={onClose}>Done</Button>}>
        {recipe.setup ? <Markdown text={recipe.setup} /> : <p>Write this in {made.name}, where it asks for a webhook.</p>}
        <div className="space-y-1.5">
          <h3 className="text-[13px] font-medium">Address</h3>
          <CopyLink url={made.url ?? ''} label="Webhook address" />
        </div>
        {made.signing_key && (
          <div className="space-y-1.5">
            <h3 className="text-[13px] font-medium">Signing key</h3>
            <CopyLink url={made.signing_key} label="Signing key" />
          </div>
        )}
        {recipe.signed === 'theirs' && !theirKey.trim() && (
          <p className="text-attention">{made.name} gives you a signing key. Write it here, in Change, or nothing gets in.</p>
        )}
        <p className="text-[13px] text-muted-foreground">
          {made.signing_key ? 'Copy both now: they are not shown again.' : 'Copy it now: it is not shown again.'}
        </p>
      </Dialog>
    )
  }
  if (made) {
    return (
      <Dialog title={`Address for ${made.name}`} onClose={onClose} actions={<Button onClick={onClose}>Done</Button>}>
        <p>
          Paste it in {made.name}, where it asks for a webhook. Copy it now: it is not shown again, and whoever has it can write
          here as {made.name}.
        </p>
        <CopyLink url={made.url ?? ''} label="Webhook address" />
        <p className="text-[13px] text-muted-foreground">
          It takes the same JSON as a Slack webhook, <code>{'{"text": "…"}'}</code>, or plain text. With{' '}
          <code>{'"thread": "…"'}</code>, what has the same one goes together. Any other JSON is shown as it is.
        </p>
      </Dialog>
    )
  }
  return (
    <Dialog
      title="Add a connector"
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" form={form} disabled={!channel || create.isPending || read.isPending || (!!recipe && chosen.length === 0)}>
            {what === 'app' ? 'Create key' : what === 'own' && !recipe ? 'Read the recipe' : 'Create address'}
          </Button>
        </>
      }
    >
      <form
        id={form}
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (what === 'own' && !recipe) read.mutate()
          else create.mutate()
        }}
      >
        <Field label="Name" hint="What it brings is signed with it.">
          {(p) => (
            <Input {...p} required autoFocus maxLength={80} placeholder={what === 'app' ? 'WhatsApp' : 'Sentry'} value={name} onChange={(e) => setName(e.target.value)} />
          )}
        </Field>
        <Field label="What it does" hint={options.find((k) => k.value === what)?.hint}>
          {(p) => <Select {...p} aria-label="What it does" className="w-full" value={what} options={options} onChange={change} />}
        </Field>
        {!room && <ChannelField value={channel} onChange={setChannel} hint="Everyone in it reads what the connector brings." />}
        {what === 'own' && (
          <RecipeText
            value={text}
            onChange={(next) => {
              setText(next)
              setPicked(undefined)
              read.reset()
            }}
          />
        )}
        {recipe && <EventRows recipe={recipe} chosen={chosen} onChange={setPicked} />}
        {recipe?.signed === 'theirs' && (
          <Field label="Signing key" hint={`${recipe.name} gives it. You can also write it later.`}>
            {(p) => (
              <Input {...p} type="password" autoComplete="off" maxLength={500} value={theirKey} onChange={(e) => setTheirKey(e.target.value)} />
            )}
          </Field>
        )}
      </form>
      {recipe && channel && <TryRecipe key={what} room={channel} recipe={known?.id ? { recipe: known.id } : { recipe_text: text }} />}
      <FormError error={recipes.error ?? read.error ?? create.error} />
    </Dialog>
  )
}
