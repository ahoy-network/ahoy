import { useMutation } from '@tanstack/react-query'
import { Copy, Pencil, Reply, Trash2 } from 'lucide-react'
import { memo, useState, type MouseEvent, type PointerEvent } from 'react'
import { useNavigate } from 'react-router-dom'

import { AgentBadge, Avatar, GuestBadge } from '@/components/Avatar'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { AskedHere } from '@/components/CallAsk'
import { AskAgent } from '@/components/conversation/AskAgent'
import { DraftCard } from '@/components/conversation/DraftCard'
import { ActionBar, ActionSheet, MORE } from '@/components/conversation/MessageActions'
import { Foldable } from '@/components/conversation/Foldable'
import { ThreadLine } from '@/components/conversation/ThreadLine'
import { Receipts } from '@/components/conversation/Receipts'
import { FormError } from '@/components/Field'
import { FileIcon, Files } from '@/components/Files'
import { Markdown } from '@/components/Markdown'
import { TextBox } from '@/components/TextBox'
import { Button } from '@/components/ui/button'
import type { MenuItem } from '@/components/ui/menu'
import { firstName } from '@/lib/agents'
import { deleteMessage, editMessage, type Draft, type Message } from '@/lib/api'
import type { Asked } from '@/lib/asked'
import type { Conversation, Outgoing } from '@/lib/conversation'
import { useCopy } from '@/lib/copy'
import { useSwipe } from '@/lib/drag'
import { learnHold, useHold } from '@/lib/hold'
import { useTouch } from '@/lib/media'
import { nameOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'
import { sends } from '@/lib/writing'

const clock = new Intl.DateTimeFormat(undefined, { timeStyle: 'short' })
const full = new Intl.DateTimeFormat(undefined, { dateStyle: 'full', timeStyle: 'short' })

interface Props {
  conversation: Conversation
  message: Message
  /** The caller. */
  me: string
  /** Follows another by the same author, so it does not say who again. */
  follows?: boolean
  inThread?: boolean
  /** The page where its thread opens, when it is not this one. */
  place?: string
  canPost: boolean
  /** Of an agent's message: its owner's name. */
  owner?: string
  /** An agent speaks as itself, as in a chat with it. Elsewhere its person speaks, with it. */
  apart?: boolean
  /** Says what became of it in the inboxes of the agents it reached. */
  receipts?: boolean
  /** Offers one of the caller's agents to prepare the answer: at hand, or in plain sight. */
  ask?: 'offer' | 'show'
  /** An answer to it that only the caller sees. */
  drafts?: Draft[]
  /** What agents of the caller ask to do about it. */
  calls?: Asked[]
  /** It is among what was said elsewhere, so it says that it came through Ahoy. */
  viaAhoy?: boolean
  /** The one that someone came to see. */
  at?: boolean
  /** It starts unfolded, however long it is. */
  whole?: boolean
}

export const MessageItem = memo(function MessageItem({
  conversation,
  message,
  me,
  follows,
  inThread,
  place = '',
  canPost,
  owner,
  apart,
  receipts,
  viaAhoy,
  whole,
  at: sought,
  ask,
  drafts = [],
  calls,
}: Props) {
  const [sheet, setSheet] = useState<'actions' | 'agents'>()
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const { copied, copy } = useCopy(true)
  const remove = useMutation({
    mutationFn: () => deleteMessage(message.room_id, message.id),
    onSuccess: () => {
      setDeleting(false)
      return conversation.hear()
    },
  })
  const touch = useTouch()
  const navigate = useNavigate()
  const { author, actions, replies } = message
  const at = new Date(message.created_at)
  const agent = author.kind === 'agent'
  const asPerson = agent && !apart && !author.bot
  const person = owner ?? author.handle.split('/')[0]
  const notice = author.kind === 'notice'
  const mine = author.user_id === me
  const name = mine && (!agent || asPerson) ? 'You' : asPerson ? person || 'Unknown' : nameOf(author)
  const thread = `${place}?thread=${message.id}`
  const answers = !inThread && canPost
  const items: MenuItem[] = []
  if (message.body) items.push({ label: 'Copy text', icon: Copy, onSelect: () => copy(message.body) })
  if (actions.includes('edit') && canPost) items.push({ label: 'Edit', icon: Pencil, onSelect: () => setEditing(true) })
  if (actions.includes('delete') && canPost) {
    items.push({ label: 'Delete', icon: Trash2, danger: true, apart: items.length > 0, onSelect: () => setDeleting(true) })
  }
  const acts = !editing && !message.deleted_at && (answers || ask === 'offer' || items.length > 0)
  const swipe = useSwipe(touch && acts && answers ? () => void navigate(thread) : undefined)
  const hold = useHold(() => {
    swipe.cancel()
    learnHold()
    setSheet('actions')
  })

  const finger = {
    ...hold,
    onPointerDown: (e: PointerEvent<HTMLElement>) => {
      hold.onPointerDown(e)
      swipe.onPointerDown(e)
    },
    onPointerMove: (e: PointerEvent<HTMLElement>) => {
      hold.onPointerMove(e)
      swipe.onPointerMove(e)
    },
    onPointerUp: (e: PointerEvent<HTMLElement>) => {
      hold.onPointerUp()
      swipe.onPointerUp(e)
    },
    onPointerCancel: (e: PointerEvent<HTMLElement>) => {
      hold.onPointerCancel()
      swipe.onPointerCancel(e)
    },
    onClickCapture: (e: MouseEvent) => {
      hold.onClickCapture(e)
      if (!swipe.pulled(e)) return
      e.preventDefault()
      e.stopPropagation()
    },
  }

  return (
    <li
      data-at={sought || undefined}
      className={cn(
        'group relative mx-3 rounded-md px-2 py-0.5 hover:bg-hover',
        sought && 'animate-sought',
        !follows && 'mt-2.5 pt-1',
        sheet && 'bg-hover',
      )}
    >
      {touch && acts && answers && (
        <span aria-hidden className="absolute top-1/2 right-2 grid size-8 -translate-y-1/2 place-items-center rounded-full bg-sunk opacity-(--pull)">
          <Reply className="size-4 text-muted-foreground" />
        </span>
      )}
      <div
        className={cn('flex gap-2.5', touch && acts && 'touch-pan-y touch-pinch-zoom select-none [-webkit-touch-callout:none]')}
        {...(touch && acts ? finger : undefined)}
      >
      {follows ? (
        <time
          dateTime={message.created_at}
          title={full.format(at)}
          className="flex h-5 w-[calc(32px*var(--face,1))] shrink-0 justify-end pt-0.5 text-[11px] whitespace-nowrap text-transparent tabular-nums group-hover:text-faint"
        >
          {clock.format(at)}
        </time>
      ) : (
        <Avatar
          user={author.user_id}
          agent={author.workspace_id}
          name={asPerson ? person || '?' : nameOf(author)}
          kind={asPerson ? 'person' : author.kind}
        />
      )}
      <div className="min-w-0 flex-1">
        {!follows && (
          <p className="flex flex-wrap items-baseline gap-x-1.5">
            <span title={author.handle ? `@${author.handle}` : undefined} className="truncate font-semibold">
              {name}
            </span>{' '}
            {author.guest && <GuestBadge />}{' '}
            {asPerson && (
              <span title="Written by their agent" className="shrink-0 text-[13px] text-muted-foreground">
                with {nameOf(author)}
              </span>
            )}
            {message.prepared_with && (
              <span title="Their agent helped them write it" className="shrink-0 text-[13px] text-muted-foreground">
                with {nameOf(message.prepared_with)}
              </span>
            )}
            {agent && !asPerson && <AgentBadge owner={person ? firstName(person) : 'its owner'} mine={mine} bot={author.bot} />}{' '}
            <time
              dateTime={message.created_at}
              title={full.format(at)}
              className="ml-0.5 shrink-0 text-xs text-faint tabular-nums"
            >
              {clock.format(at)}
            </time>
            {notice && (
              <span title="Another system sent it" className="shrink-0 text-xs text-faint">
                notice
              </span>
            )}
            {author.kind === 'outside' && (
              <span
                title={message.ours ? 'Someone of your team, from another program' : 'Not in this server. They read only what you send them'}
                className="max-w-48 truncate text-xs text-faint"
              >
                {message.ours ? 'your team' : 'outside'}
                {/* People choose their name, and this tells them apart. */}
                {author.outside_id && ` · ${author.outside_id}`}
              </span>
            )}
            {message.scheduled && (
              <span title="Written before, to be sent at this time" className="shrink-0 text-xs text-faint">
                scheduled
              </span>
            )}
            {viaAhoy && <span className="shrink-0 text-xs text-faint">via Ahoy</span>}
          </p>
        )}
        {editing && !message.deleted_at ? (
          <EditForm conversation={conversation} message={message} onDone={() => setEditing(false)} />
        ) : (
          <Foldable whole={whole}>
            <Body message={message} me={me} />
          </Foldable>
        )}
        {!message.deleted_at && <Files files={message.files} />}
        {ask === 'show' && !message.deleted_at && (
          <AskAgent message={message} onOpen={touch ? () => setSheet('agents') : undefined} />
        )}
        {drafts.length > 0 && (
          <div data-no-hold className="select-text">
            {drafts.map((d) => (
              <DraftCard key={d.id} draft={d} />
            ))}
          </div>
        )}
        <AskedHere calls={calls ?? []} />
        {!message.deleted_at && <Delivery message={message} />}
        {receipts && !message.deleted_at && <Receipts message={message} />}
        {!inThread && replies > 0 && (
          <ThreadLine message={message} to={thread} apart={apart} />
        )}
      </div>
      </div>
      {acts && !touch && (
        <ActionBar
          message={message}
          thread={answers ? thread : undefined}
          ask={ask === 'offer'}
          items={items}
          follows={follows}
        />
      )}
      {/* Whoever hears the page instead of seeing it cannot hold a message. */}
      {acts && touch && (
        <button type="button" className="sr-only" aria-haspopup="dialog" onClick={() => setSheet('actions')}>
          {MORE}
        </button>
      )}
      {sheet && (
        <ActionSheet
          message={message}
          name={name}
          me={me}
          ask={!!ask}
          choosing={sheet === 'agents'}
          items={items}
          onReply={answers ? () => void navigate(thread) : undefined}
          onClose={() => setSheet(undefined)}
        />
      )}
      {copied !== undefined && (
        <p
          role="status"
          className="pointer-events-none fixed inset-x-4 bottom-28 z-20 mx-auto w-fit animate-arrive rounded-md bg-primary px-3 py-1.5 text-[13px] text-primary-foreground"
        >
          {copied ? 'Copied' : 'The browser did not allow copying it'}
        </p>
      )}
      {deleting && (
        <ConfirmDialog
          title="Delete this message?"
          action="Delete"
          danger
          pending={remove.isPending}
          error={remove.error}
          onConfirm={() => remove.mutate()}
          onClose={() => setDeleting(false)}
        >
          Nobody will be able to read it.
        </ConfirmDialog>
      )}
      <FormError error={deleting ? null : remove.error} />
    </li>
  )
})

/** What became of what was sent to someone outside. */
function Delivery({ message: { delivery, delivery_error, outside } }: { message: Message }) {
  if (!delivery) return null
  const who = outside || 'them'
  if (delivery === 'failed') {
    return (
      <p role="alert" className="text-[13px] text-destructive">
        {who} did not get it{delivery_error ? `: ${delivery_error}` : '.'}
      </p>
    )
  }
  return <p className="text-xs text-faint">{delivery === 'sent' ? `Sent to ${who}` : `Sending to ${who}…`}</p>
}

function Body({ message, me }: { message: Message; me: string }) {
  if (message.deleted_at) return <p className="text-sm text-muted-foreground italic">This message was deleted.</p>
  if (!message.body && !message.edited_at) return null
  return (
    <Markdown
      text={message.body}
      mentions={message.mentions}
      me={me}
      after={
        message.edited_at && (
          <span className="text-xs text-muted-foreground" title={full.format(new Date(message.edited_at))}>
            {' '}
            (edited)
          </span>
        )
      }
    />
  )
}

function EditForm({
  conversation,
  message,
  onDone,
}: {
  conversation: Conversation
  message: Message
  onDone: () => void
}) {
  const [text, setText] = useState(message.body)
  const body = text.trim()
  const complete = !!body || !!message.files?.length
  const save = useMutation({
    mutationFn: () => editMessage(message.room_id, message.id, body),
    onSuccess: (saved) => {
      conversation.merge([saved])
      onDone()
    },
  })
  const submit = () => {
    if (body === message.body) onDone()
    else if (complete && !save.isPending) save.mutate()
  }
  return (
    <form
      className="space-y-2 py-1"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <TextBox
        aria-label="Edit message"
        autoFocus
        className="max-h-60 w-full rounded-md border border-input bg-background text-[15px] leading-[22px] finger:leading-[1.35] focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50 [&_.cm-content]:px-3! [&_.cm-content]:py-1.5!"
        value={text}
        mentions={message.mentions}
        onWrite={setText}
        onKey={(e, view) => {
          if (e.key === 'Escape') onDone()
          else if (sends(e, view)) submit()
          else return false
          return true
        }}
      />
      <div className="flex gap-2">
        <Button type="submit" size="sm" disabled={!complete || save.isPending}>
          Save
        </Button>
        <Button type="button" variant="ghost" size="sm" onClick={onDone}>
          Cancel
        </Button>
      </div>
      <FormError error={save.error} />
    </form>
  )
}

/** A message that is not in the room yet. */
export function OutgoingItem({ conversation, item }: { conversation: Conversation; item: Outgoing }) {
  return (
    <li className="mt-2 py-1 pr-5 pl-[calc(30px+32px*var(--face,1))]">
      {item.body && <Markdown text={item.body} className={cn(!item.error && 'text-muted-foreground')} />}
      {item.files.map((f) => (
        <p key={f.id} className="flex items-center gap-2 text-[13px] text-muted-foreground">
          <FileIcon name={f.name} /> <span className="min-w-0 truncate">{f.name}</span>
        </p>
      ))}
      {item.error ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="alert" className="text-sm text-destructive">
            Not sent: {item.error.message}
          </p>
          <Button variant="outline" size="sm" onClick={() => conversation.retry(item.key)}>
            Send again
          </Button>
          <Button variant="ghost" size="sm" onClick={() => conversation.discard(item.key)}>
            Discard
          </Button>
        </div>
      ) : (
        <p className="text-xs text-muted-foreground">Sending…</p>
      )}
    </li>
  )
}
