import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { ConnectorAgents } from '@/components/ConnectorAgents'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { LinkPhone } from '@/components/LinkPhone'
import { Markdown } from '@/components/Markdown'
import { PagedList } from '@/components/PagedList'
import { EventRows, ReadingDialog, RecipeText, TryRecipe } from '@/components/Recipes'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, type Option } from '@/components/ui/select'
import {
  adoptNoticeSource,
  createNoticeSource,
  fetchNoticeSources,
  fetchRecipes,
  removeNoticeSource,
  tryRecipe,
  type NoticeSource,
  type Recipe,
  type Room,
} from '@/lib/api'
import { usePaged } from '@/lib/paged'

const when = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** An app asks every few seconds, so after this it is not running. */
const GONE = 2 * 60_000

/** Besides these, a recipe of Ahoy goes by its id. */
type What = 'hook' | 'app' | 'own' | `recipe:${string}`

const KINDS: Option<What>[] = [
  { value: 'hook', label: 'Sends notices', hint: 'A monitor or a form writes here, in the words it chooses. It gets an address.' },
  {
    value: 'app',
    label: 'Talks with people',
    hint: 'A program brings what people outside write, and takes them your answers. It gets a key.',
  },
  { value: 'own', label: 'With a recipe of yours', hint: 'For a service that sends JSON in a form of its own.' },
]

/** What brings messages from outside to a room, for who manages it. */
export function Notices({ room }: { room: Room }) {
  const queryKey = ['rooms', room.id, 'notices']
  const sources = usePaged(queryKey, (offset) => fetchNoticeSources(room.id, offset))
  const [adding, setAdding] = useState(false)
  return (
    <Section
      title="Connectors"
      about="What other systems, and people outside, write in this channel. Give one to an agent for it to read that and, if you want, to answer."
      actions={
        <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
          Add a connector…
        </Button>
      }
    >
      <PagedList query={sources} label="Connectors" empty="None yet.">
        {(source) => <Entry room={room} source={source} queryKey={queryKey} />}
      </PagedList>
      {adding && <AddDialog room={room} queryKey={queryKey} onClose={() => setAdding(false)} />}
    </Section>
  )
}

function Entry({ room, source, queryKey }: { room: Room; source: NoticeSource; queryKey: string[] }) {
  const client = useQueryClient()
  const settle = { onSuccess: () => client.invalidateQueries({ queryKey }) }
  const remove = useMutation({ mutationFn: () => removeNoticeSource(room.id, source.id), ...settle })
  const adopt = useMutation({ mutationFn: () => adoptNoticeSource(room.id, source.id), ...settle })
  const by = source.by || 'someone'
  const [reading, setReading] = useState(false)
  const [linking, setLinking] = useState(false)
  const unlinked = source.pairing !== undefined && source.pairing.state !== 'done'
  return (
    <>
      <div className="min-w-0">
        <p className="truncate font-medium">{source.name}</p>
        <p className="text-[13px] text-muted-foreground">
          Added by {by} ·{' '}
          {source.last_used_at ? `last message ${when.format(new Date(source.last_used_at))}` : 'nothing sent yet'}
        </p>
        {unlinked && <p className="text-[13px] text-attention">Not linked{source.pairing?.problem && `: ${source.pairing.problem}`}</p>}
        {source.pairing?.state === 'done' && <p className="text-[13px] text-muted-foreground">Linked{source.pairing.account && ` · ${source.pairing.account}`}</p>}
        {source.kind === 'app' && <Sending source={source} />}
        {source.recipe && (
          <p className={source.recipe.needs_key ? 'text-[13px] text-attention' : 'text-[13px] text-muted-foreground'}>
            {source.recipe.needs_key
              ? 'It needs its signing key. Until then nothing gets in.'
              : source.seen_at
                ? `It works: ${source.name} last called ${when.format(new Date(source.seen_at))}`
                : `${source.name} has not called yet`}
          </p>
        )}
        {source.silent && (
          <p className="text-[13px] text-attention">
            It cannot write: {source.by || 'who added it'} is no longer in this channel. Take charge of it so that it goes on.
          </p>
        )}
        <FormError error={remove.error ?? adopt.error} />
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        {source.silent && (
          <Button size="sm" variant="outline" disabled={adopt.isPending} onClick={() => adopt.mutate()}>
            Take charge
          </Button>
        )}
        {unlinked && (
          <Button size="sm" variant="outline" aria-label={`Link a phone to ${source.name}`} onClick={() => setLinking(true)}>
            Link a phone…
          </Button>
        )}
        {source.recipe && (
          <Button size="sm" variant="outline" aria-label={`Change ${source.name}`} onClick={() => setReading(true)}>
            Change…
          </Button>
        )}
        <ConfirmButton
          danger
          label="Remove"
          question={`Disconnect ${source.name}? Its ${source.kind === 'app' ? 'key' : 'address'} stops working.`}
          disabled={remove.isPending}
          onConfirm={() => remove.mutate()}
        />
      </div>
      <ConnectorAgents room={room} source={source} queryKey={queryKey} />
      {linking && (
        <LinkPhone
          room={room}
          source={source}
          onClose={() => {
            setLinking(false)
            void client.invalidateQueries({ queryKey })
          }}
        />
      )}
      {reading && source.recipe && (
        <ReadingDialog room={room} source={source} reading={source.recipe} queryKey={queryKey} onClose={() => setReading(false)} />
      )}
    </>
  )
}

/** Whether an app is there to take the answers. */
function Sending({ source }: { source: NoticeSource }) {
  const [now] = useState(() => Date.now())
  const seen = source.seen_at ? Date.parse(source.seen_at) : undefined
  const there = seen !== undefined && now - seen < GONE
  const waiting = `${source.waiting} ${source.waiting === 1 ? 'message waits' : 'messages wait'} to be sent`
  if (there && source.waiting === 0) return <p className="text-[13px] text-muted-foreground">Connected</p>
  if (there) return <p className="text-[13px] text-muted-foreground">Connected · {waiting}</p>
  return (
    <p className={source.waiting > 0 ? 'text-[13px] text-attention' : 'text-[13px] text-muted-foreground'}>
      {seen === undefined ? 'It has not connected yet' : `Not connected since ${when.format(seen)}`}
      {source.waiting > 0 && ` · ${waiting}`}
    </p>
  )
}

function AddDialog({ room, queryKey, onClose }: { room: Room; queryKey: string[]; onClose: () => void }) {
  const client = useQueryClient()
  const form = useId()
  const [name, setName] = useState('')
  const [what, setWhat] = useState<What>('hook')
  const [text, setText] = useState('')
  const [picked, setPicked] = useState<string[]>()
  const [theirKey, setTheirKey] = useState('')
  const recipes = useQuery({ queryKey: ['recipes'], queryFn: fetchRecipes, staleTime: Infinity })
  // One of yours is read by the server before anything is created.
  const read = useMutation({ mutationFn: () => tryRecipe(room.id, { recipe_text: text }) })
  const known = recipes.data?.find((r) => what === `recipe:${r.id}`)
  const recipe: Recipe | undefined = known ?? (what === 'own' ? read.data?.recipe : undefined)
  const chosen = picked ?? recipe?.events.filter((e) => e.usual).map((e) => e.id) ?? []
  const options: Option<What>[] = [
    ...(recipes.data ?? []).map((r) => ({ value: `recipe:${r.id}` as const, label: r.name, hint: `${r.about}.` })),
    ...KINDS,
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
      createNoticeSource(room.id, {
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
          <Button type="submit" form={form} disabled={create.isPending || read.isPending || (!!recipe && chosen.length === 0)}>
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
            <Input {...p} required autoFocus maxLength={80} placeholder="Sentry" value={name} onChange={(e) => setName(e.target.value)} />
          )}
        </Field>
        <Field label="What it does" hint={options.find((k) => k.value === what)?.hint}>
          {(p) => <Select {...p} aria-label="What it does" className="w-full" value={what} options={options} onChange={change} />}
        </Field>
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
      {recipe && <TryRecipe key={what} room={room} recipe={known?.id ? { recipe: known.id } : { recipe_text: text }} />}
      <FormError error={recipes.error ?? read.error ?? create.error} />
    </Dialog>
  )
}
