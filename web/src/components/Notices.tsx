import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { createNoticeSource, fetchNoticeSources, removeNoticeSource, type NoticeSource, type Room } from '@/lib/api'
import { usePaged } from '@/lib/paged'

const when = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** The other systems that write in a room, for who manages it. */
export function Notices({ room }: { room: Room }) {
  const queryKey = ['rooms', room.id, 'notices']
  const sources = usePaged(queryKey, (offset) => fetchNoticeSources(room.id, offset))
  const [adding, setAdding] = useState(false)
  return (
    <Section
      title="Notices from other systems"
      about="A monitor, a form or a repository can write in this channel. An agent answers them only if its owner wants."
      actions={
        <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
          Add a system…
        </Button>
      }
    >
      <PagedList query={sources} label="Systems that send notices" empty="None yet.">
        {(source) => <Entry room={room} source={source} queryKey={queryKey} />}
      </PagedList>
      {adding && <AddDialog room={room} queryKey={queryKey} onClose={() => setAdding(false)} />}
    </Section>
  )
}

function Entry({ room, source, queryKey }: { room: Room; source: NoticeSource; queryKey: string[] }) {
  const client = useQueryClient()
  const remove = useMutation({
    mutationFn: () => removeNoticeSource(room.id, source.id),
    onSuccess: () => client.invalidateQueries({ queryKey }),
  })
  return (
    <>
      <div className="min-w-0">
        <p className="truncate font-medium">{source.name}</p>
        <p className="text-[13px] text-muted-foreground">
          Added by {source.by || 'someone'} ·{' '}
          {source.last_used_at ? `last notice ${when.format(new Date(source.last_used_at))}` : 'nothing sent yet'}
        </p>
        {source.silent && (
          <p className="text-[13px] text-attention">
            It cannot write: {source.by || 'who added it'} is no longer in this channel. Add it again.
          </p>
        )}
        <FormError error={remove.error} />
      </div>
      <ConfirmButton
        danger
        label="Remove"
        question={`Stop the notices of ${source.name}? Its address stops working.`}
        disabled={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </>
  )
}

function AddDialog({ room, queryKey, onClose }: { room: Room; queryKey: string[]; onClose: () => void }) {
  const client = useQueryClient()
  const form = useId()
  const [name, setName] = useState('')
  const create = useMutation({
    mutationFn: () => createNoticeSource(room.id, name),
    onSuccess: () => client.invalidateQueries({ queryKey }),
  })
  const made = create.data
  if (made) {
    return (
      <Dialog title={`Address for ${made.name}`} onClose={onClose} actions={<Button onClick={onClose}>Done</Button>}>
        <p>
          Paste it in {made.name}, where it asks for a webhook. Copy it now: it is not shown again, and whoever has it can write
          here as {made.name}.
        </p>
        <CopyLink url={made.url} label="Webhook address" />
        <p className="text-[13px] text-muted-foreground">
          It takes the same JSON as a Slack webhook, <code>{'{"text": "…"}'}</code>, or plain text. Any other JSON is shown as it
          is.
        </p>
      </Dialog>
    )
  }
  return (
    <Dialog
      title="Add a system"
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" form={form} disabled={create.isPending}>
            Create address
          </Button>
        </>
      }
    >
      <form
        id={form}
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <Field label="Name" hint="Its notices are signed with it.">
          {(p) => (
            <Input {...p} required autoFocus maxLength={80} placeholder="Sentry" value={name} onChange={(e) => setName(e.target.value)} />
          )}
        </Field>
      </form>
      <FormError error={create.error} />
    </Dialog>
  )
}
