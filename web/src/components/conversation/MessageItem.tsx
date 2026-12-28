import { useMutation } from '@tanstack/react-query'
import { memo, useState } from 'react'
import { Link } from 'react-router-dom'

import { AgentBadge, Avatar } from '@/components/Avatar'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Receipts } from '@/components/conversation/Receipts'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { deleteMessage, editMessage, type Message } from '@/lib/api'
import type { Conversation, Outgoing } from '@/lib/conversation'
import { piecesOf } from '@/lib/mentions'
import { nameOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'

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
  canPost: boolean
  /** Of an agent's message: its owner's first name. */
  owner?: string
  /** Says what became of it in the inboxes of the agents it reached. */
  receipts?: boolean
  /** It is among what was said elsewhere, so it says that it came through Ahoy. */
  viaAhoy?: boolean
}

export const MessageItem = memo(function MessageItem({
  conversation,
  message,
  me,
  follows,
  inThread,
  canPost,
  owner,
  receipts,
  viaAhoy,
}: Props) {
  const [editing, setEditing] = useState(false)
  const remove = useMutation({
    mutationFn: () => deleteMessage(message.room_id, message.id),
    onSuccess: () => conversation.hear(),
  })
  const { author, actions, replies } = message
  const at = new Date(message.created_at)
  const callsMe = message.mentions.some((m) => m.user_id === me && !m.workspace_id)
  const agent = author.kind === 'agent'

  return (
    <li
      className={cn(
        'group relative flex gap-3 px-4 py-0.5 hover:bg-sidebar sm:px-6',
        !follows && 'mt-3 pt-1',
        callsMe && 'border-l-2 border-attention-dot bg-attention-soft hover:bg-attention-soft',
      )}
    >
      {follows ? (
        <time
          dateTime={message.created_at}
          title={full.format(at)}
          className="flex h-5 w-9 shrink-0 justify-end pt-0.5 text-[11px] whitespace-nowrap text-transparent tabular-nums group-hover:text-faint"
        >
          {clock.format(at)}
        </time>
      ) : (
        <Avatar user={author.user_id} name={nameOf(author)} kind={author.kind} size={36} />
      )}
      <div className="min-w-0 flex-1">
        {!follows && (
          <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
            <span className="truncate font-semibold">{author.user_id === me && !agent ? 'You' : nameOf(author)}</span>{' '}
            {agent ? (
              <AgentBadge user={author.user_id} owner={owner ?? 'its owner'} mine={author.user_id === me} />
            ) : (
              author.handle && <span className="truncate text-muted-foreground">@{author.handle}</span>
            )}{' '}
            <time dateTime={message.created_at} title={full.format(at)} className="shrink-0 text-xs text-faint tabular-nums">
              {clock.format(at)}
            </time>
            {viaAhoy && <span className="shrink-0 text-xs text-faint">via Ahoy</span>}
          </p>
        )}
        {editing && !message.deleted_at ? (
          <EditForm conversation={conversation} message={message} onDone={() => setEditing(false)} />
        ) : (
          <Body message={message} me={me} />
        )}
        {receipts && !message.deleted_at && <Receipts message={message} />}
        {!inThread && replies > 0 && (
          <Link to={`?thread=${message.id}`} className="text-sm font-medium text-link underline-offset-4 hover:underline">
            {replies} {replies === 1 ? 'reply' : 'replies'}
          </Link>
        )}
      </div>
      {!editing && !message.deleted_at && (
        <div className="absolute -top-4 right-6 flex items-center gap-1 rounded-md border bg-card p-0.5 opacity-0 shadow-xs group-focus-within:opacity-100 group-hover:opacity-100 pointer-coarse:static pointer-coarse:mt-1 pointer-coarse:w-fit pointer-coarse:opacity-100">
          {!inThread && canPost && (
            <Button asChild variant="ghost" size="sm">
              <Link to={`?thread=${message.id}`}>Reply</Link>
            </Button>
          )}
          {actions.includes('edit') && canPost && (
            <Button variant="ghost" size="sm" onClick={() => setEditing(true)}>
              Edit
            </Button>
          )}
          {actions.includes('delete') && canPost && (
            <ConfirmButton
              label="Delete"
              question="Delete this message?"
              disabled={remove.isPending}
              onConfirm={() => remove.mutate()}
            />
          )}
        </div>
      )}
      <FormError error={remove.error} />
    </li>
  )
})

function Body({ message, me }: { message: Message; me: string }) {
  if (message.deleted_at) return <p className="text-sm text-muted-foreground italic">This message was deleted.</p>
  return (
    <p className="text-sm break-words whitespace-pre-wrap">
      {piecesOf(message.body, message.mentions).map((piece, i) => {
        if (piece.kind === 'link') {
          return (
            <a key={i} href={piece.text} target="_blank" rel="noreferrer" className="underline underline-offset-2">
              {piece.text}
            </a>
          )
        }
        if (piece.mention) {
          const mine = piece.mention.user_id === me && !piece.mention.workspace_id
          return (
            <span key={i} className={cn('rounded bg-accent-soft px-0.5 font-medium text-link', mine && 'bg-attention-soft text-attention')}>
              {piece.text}
            </span>
          )
        }
        return piece.text
      })}
      {message.edited_at && (
        <span className="text-xs text-muted-foreground" title={full.format(new Date(message.edited_at))}>
          {' '}
          (edited)
        </span>
      )}
    </p>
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
  const save = useMutation({
    mutationFn: () => editMessage(message.room_id, message.id, body),
    onSuccess: (saved) => {
      conversation.merge([saved])
      onDone()
    },
  })
  const submit = () => {
    if (body === message.body) onDone()
    else if (body && !save.isPending) save.mutate()
  }
  return (
    <form
      className="space-y-2 py-1"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <textarea
        aria-label="Edit message"
        autoFocus
        className="field-sizing-content max-h-60 w-full resize-none rounded-md border border-input bg-background px-3 py-1.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50"
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return
          if (e.key === 'Escape') onDone()
          if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault()
            submit()
          }
        }}
      />
      <div className="flex gap-2">
        <Button type="submit" size="sm" disabled={!body || save.isPending}>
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
    <li className="mt-2 py-1 pr-6 pl-[72px]">
      <p className={cn('text-sm break-words whitespace-pre-wrap', !item.error && 'text-muted-foreground')}>{item.body}</p>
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
