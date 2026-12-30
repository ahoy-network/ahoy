import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Markdown } from '@/components/Markdown'
import { Rows, SwitchRow } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { changeNoticeSource, tryRecipe, type NoticeSource, type Reading, type Recipe, type RecipeRef, type Room } from '@/lib/api'

/** The events of a recipe, to choose which are told in the channel. */
export function EventRows({ recipe, chosen, onChange }: { recipe: Recipe; chosen: string[]; onChange: (chosen: string[]) => void }) {
  return (
    <div className="space-y-1.5">
      <h3 className="text-[13px] font-medium">What it tells</h3>
      <Rows label="What it tells">
        {recipe.events.map((e) => (
          <SwitchRow
            key={e.id}
            title={e.name}
            checked={chosen.includes(e.id)}
            onChange={(on) => onChange(on ? [...chosen, e.id] : chosen.filter((id) => id !== e.id))}
          />
        ))}
      </Rows>
    </div>
  )
}

export function RecipeText({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  return (
    <div className="space-y-1.5">
      <Field label="Recipe" hint="A YAML that says what each thing the service sends means.">
        {(p) => (
          <Textarea
            {...p}
            required
            rows={12}
            spellCheck={false}
            className="font-mono text-[13px]"
            value={value}
            onChange={(e) => onChange(e.target.value)}
          />
        )}
      </Field>
      <a
        href="https://github.com/ahoy-network/ahoy/blob/main/docs/integrations/recipes.md"
        target="_blank"
        rel="noreferrer"
        className="text-[13px] text-link underline-offset-4 hover:underline"
      >
        How to write one
      </a>
    </div>
  )
}

/** Reads "Name: value" lines, as services show the headers of what they sent. */
function headersOf(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const at = line.indexOf(':')
    if (at > 0) out[line.slice(0, at).trim()] = line.slice(at + 1).trim()
  }
  return out
}

/** Shows what a recipe makes of something that the service sent, without posting it. */
export function TryRecipe({ room, recipe }: { room: string; recipe: RecipeRef }) {
  const [open, setOpen] = useState(false)
  const [headers, setHeaders] = useState('')
  const [body, setBody] = useState('')
  const attempt = useMutation({ mutationFn: () => tryRecipe(room, { ...recipe, headers: headersOf(headers), body }) })
  if (!open) {
    return (
      <Button type="button" size="sm" variant="ghost" className="-ml-2.5" onClick={() => setOpen(true)}>
        Try it with an example…
      </Button>
    )
  }
  const got = attempt.data
  return (
    <section aria-label="Try it" className="space-y-3 rounded-lg border p-4">
      <p className="text-[13px] text-muted-foreground">Paste something that the service sent. Nothing is posted in the channel.</p>
      <Field label="Headers" hint="One in each line. GitHub shows them in Recent Deliveries.">
        {(p) => (
          <Textarea
            {...p}
            rows={2}
            spellCheck={false}
            placeholder="X-GitHub-Event: pull_request"
            className="font-mono text-[13px]"
            value={headers}
            onChange={(e) => setHeaders(e.target.value)}
          />
        )}
      </Field>
      <Field label="Body">
        {(p) => (
          <Textarea {...p} rows={6} spellCheck={false} className="font-mono text-[13px]" value={body} onChange={(e) => setBody(e.target.value)} />
        )}
      </Field>
      <Button type="button" size="sm" variant="outline" disabled={attempt.isPending || !body.trim()} onClick={() => attempt.mutate()}>
        See the message
      </Button>
      <FormError error={attempt.error} />
      {got && !got.event && <p className="text-[13px]">It is none of the events of this recipe, so nothing would be posted.</p>}
      {got?.event && (
        <div role="status" className="space-y-2">
          <p className="text-[13px] text-muted-foreground">
            {got.event.name}
            {got.thread && ` · in the thread “${got.thread}”`}
          </p>
          <div className="rounded-md bg-muted px-3 py-2 text-sm">
            <Markdown text={got.text ?? ''} />
          </div>
        </div>
      )}
    </section>
  )
}

/** Changes how a connector with a recipe reads what comes. */
export function ReadingDialog({
  room,
  source,
  reading,
  queryKey,
  onClose,
}: {
  room: Room
  source: NoticeSource
  reading: Reading
  queryKey: string[]
  onClose: () => void
}) {
  const client = useQueryClient()
  const [chosen, setChosen] = useState(reading.chosen)
  const [text, setText] = useState(reading.text ?? '')
  const [key, setKey] = useState('')
  const rewritten = text !== (reading.text ?? '')
  const save = useMutation({
    mutationFn: () =>
      changeNoticeSource(room.id, source.id, {
        // Another text may have other events: they are chosen once it is saved.
        ...(rewritten ? { recipe_text: text } : { events: chosen }),
        ...(key.trim() && { signing_key: key.trim() }),
      }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey })
      onClose()
    },
  })
  return (
    <Dialog
      title={source.name}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={save.isPending || (!rewritten && chosen.length === 0)} onClick={() => save.mutate()}>
            Save
          </Button>
        </>
      }
    >
      {rewritten ? (
        <p className="text-[13px] text-muted-foreground">Save the recipe to choose among its events.</p>
      ) : (
        <EventRows recipe={reading} chosen={chosen} onChange={setChosen} />
      )}
      {!reading.id && <RecipeText value={text} onChange={setText} />}
      {reading.signed && (
        <Field
          label={reading.needs_key ? 'Signing key' : 'Another signing key'}
          hint={reading.needs_key ? 'Copy it from the service.' : 'Only if it changed in the service. Empty, the present one stays.'}
        >
          {(p) => <Input {...p} type="password" autoComplete="off" maxLength={500} value={key} onChange={(e) => setKey(e.target.value)} />}
        </Field>
      )}
      <TryRecipe room={room.id} recipe={reading.id ? { recipe: reading.id } : { recipe_text: text }} />
      <FormError error={save.error} />
    </Dialog>
  )
}
