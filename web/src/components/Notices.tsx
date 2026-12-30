import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { ConnectorAgents } from '@/components/ConnectorAgents'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, type Option } from '@/components/ui/select'
import {
  adoptNoticeSource,
  createNoticeSource,
  fetchNoticeSources,
  removeNoticeSource,
  type NoticeSource,
  type Room,
} from '@/lib/api'
import { usePaged } from '@/lib/paged'

const when = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** An app asks every few seconds, so after this it is not running. */
const GONE = 2 * 60_000

const KINDS: Option<NoticeSource['kind']>[] = [
  { value: 'hook', label: 'Sends notices', hint: 'A monitor, a form or a repository writes here. It gets an address.' },
  {
    value: 'app',
    label: 'Talks with people',
    hint: 'A program brings what people outside write, and takes them your answers. It gets a key.',
  },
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
  return (
    <>
      <div className="min-w-0">
        <p className="truncate font-medium">{source.name}</p>
        <p className="text-[13px] text-muted-foreground">
          Added by {by} ·{' '}
          {source.last_used_at ? `last message ${when.format(new Date(source.last_used_at))}` : 'nothing sent yet'}
        </p>
        {source.kind === 'app' && <Sending source={source} />}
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
        <ConfirmButton
          danger
          label="Remove"
          question={`Disconnect ${source.name}? Its ${source.kind === 'app' ? 'key' : 'address'} stops working.`}
          disabled={remove.isPending}
          onConfirm={() => remove.mutate()}
        />
      </div>
      <ConnectorAgents room={room} source={source} queryKey={queryKey} />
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
  const [kind, setKind] = useState<NoticeSource['kind']>('hook')
  const create = useMutation({
    mutationFn: () => createNoticeSource(room.id, { name, kind }),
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
          <Button type="submit" form={form} disabled={create.isPending}>
            {kind === 'app' ? 'Create key' : 'Create address'}
          </Button>
        </>
      }
    >
      <form
        id={form}
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <Field label="Name" hint="What it brings is signed with it.">
          {(p) => (
            <Input {...p} required autoFocus maxLength={80} placeholder="Sentry" value={name} onChange={(e) => setName(e.target.value)} />
          )}
        </Field>
        <Field label="What it does" hint={KINDS.find((k) => k.value === kind)?.hint}>
          {(p) => <Select {...p} aria-label="What it does" className="w-full" value={kind} options={KINDS} onChange={setKind} />}
        </Field>
      </form>
      <FormError error={create.error} />
    </Dialog>
  )
}
