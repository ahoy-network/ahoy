import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { AddCodedConnector } from '@/components/AddCodedConnector'
import { ChannelField } from '@/components/ChannelField'
import { ChooseConnector, type Choice } from '@/components/ChooseConnector'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Markdown } from '@/components/Markdown'
import { EventRows, RecipeText, TryRecipe } from '@/components/Recipes'
import { Rows, SwitchRow } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { createNoticeSource, createServerConnector, tryRecipe, type Recipe, type Room } from '@/lib/api'

/**
 * Adds a connector to a channel. Without one it asks which, and only then it offers those that run a program:
 * that is for the settings of the server.
 */
export function AddConnector({ room, queryKey, onClose }: { room?: Room; queryKey: string[]; onClose: () => void }) {
  const [choice, setChoice] = useState<Choice>()
  const back = () => setChoice(undefined)
  if (!choice) return <ChooseConnector inChannel={!!room} onChoose={setChoice} onClose={onClose} />
  if (choice.kind === 'known') return <AddCodedConnector known={choice.connector} onBack={back} onClose={onClose} />
  if (choice.kind === 'zip') return <AddCodedConnector onBack={back} onClose={onClose} />
  return <AddSource room={room} known={choice.kind === 'recipe' ? choice.recipe : undefined} app={choice.kind === 'app'} queryKey={queryKey} onBack={back} onClose={onClose} />
}

/** One that only needs an address or, if it is an `app`, a key. */
function AddSource({
  room,
  known,
  app,
  queryKey,
  onBack,
  onClose,
}: {
  room?: Room
  /** A recipe that comes with Ahoy. */
  known?: Recipe
  app: boolean
  queryKey: string[]
  onBack: () => void
  onClose: () => void
}) {
  const client = useQueryClient()
  const form = useId()
  const [name, setName] = useState(known?.name ?? '')
  const [channel, setChannel] = useState(room?.id ?? '')
  const [own, setOwn] = useState(false) // a recipe of yours
  const [text, setText] = useState('')
  const [picked, setPicked] = useState<string[]>()
  const [theirKey, setTheirKey] = useState('')
  // One of yours is read by the server before anything is created.
  const read = useMutation({ mutationFn: () => tryRecipe(channel, { recipe_text: text }) })
  const recipe = known ?? (own ? read.data?.recipe : undefined)
  const chosen = picked ?? recipe?.events.filter((e) => e.usual).map((e) => e.id) ?? []
  const create = useMutation({
    mutationFn: () =>
      (room ? createNoticeSource : createServerConnector)(channel, {
        name,
        kind: app ? 'app' : 'hook',
        ...(recipe && {
          ...(known ? { recipe: known.id } : { recipe_text: text }),
          events: chosen,
          ...(theirKey.trim() && { signing_key: theirKey.trim() }),
        }),
      }),
    onSuccess: () => client.invalidateQueries({ queryKey }),
  })
  const made = create.data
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
      title={known ? `Add ${known.name}` : app ? 'Run it yourself' : 'Get a webhook address'}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" disabled={create.isPending} onClick={onBack}>
            Back
          </Button>
          <Button type="submit" form={form} disabled={!channel || create.isPending || read.isPending || (!!recipe && chosen.length === 0)}>
            {app ? 'Create key' : own && !recipe ? 'Read the recipe' : 'Create address'}
          </Button>
        </>
      }
    >
      <form
        id={form}
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (own && !recipe) read.mutate()
          else create.mutate()
        }}
      >
        <Field label="Name" hint="What it brings is signed with it.">
          {(p) => <Input {...p} required autoFocus maxLength={80} placeholder={app ? 'Telegram' : 'Sentry'} value={name} onChange={(e) => setName(e.target.value)} />}
        </Field>
        {!room && <ChannelField value={channel} onChange={setChannel} hint="Everyone in it reads what the connector brings." />}
        {!known && !app && (
          <Rows label="How it is read">
            <SwitchRow
              title="Read it with a recipe"
              hint={
                <>
                  For a service that sends JSON of its own: the recipe says which of it is posted, and in what words.{' '}
                  <a
                    href="https://github.com/ahoy-network/ahoy/blob/main/docs/integrations/recipes.md"
                    target="_blank"
                    rel="noreferrer"
                    className="text-link underline-offset-4 hover:underline"
                  >
                    How to write one
                  </a>
                </>
              }
              checked={own}
              onChange={setOwn}
            />
          </Rows>
        )}
        {own && (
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
      {recipe && channel && <TryRecipe room={channel} recipe={known?.id ? { recipe: known.id } : { recipe_text: text }} />}
      <FormError error={(own ? read.error : null) ?? create.error} />
    </Dialog>
  )
}
