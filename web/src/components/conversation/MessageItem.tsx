import { useMutation } from '@tanstack/react-query'
import { Bot } from 'lucide-react'
import { memo, useState } from 'react'
import { Link } from 'react-router-dom'

import { ConfirmButton } from '@/components/ConfirmButton'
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
}

export const MessageItem = memo(function MessageItem({ conversation, message, me, follows, inThread, canPost }: Props) {
  const [editing, setEditing] = useState(false)
  const remove = useMutation({
    mutationFn: () => deleteMessage(message.room_id, message.id),
    onSuccess: () => conversation.hear(),
  })
  const { author, actions, replies } = message
  const at = new Date(message.created_at)
  const callsMe = message.mentions.some((m) => m.user_id === me && !m.workspace_id)

  return (
    <li
      className={cn(
        'group relative px-6 py-1 hover:bg-muted/50',
        !follows && 'mt-2',
        callsMe && 'border-l-2 border-amber-500 bg-amber-500/10 hover:bg-amber-500/15',
      )}
    >
      {!follows && (
        <p className="flex items-center gap-2 text-sm">
          {author.kind === 'agent' && (
            <Bot className="size-4 shrink-0 text-muted-foreground" aria-label="Agent" role="img" />
          )}
          <span className="truncate font-semibold">{nameOf(author)}</span>
          {author.handle && <span className="truncate text-muted-foreground">@{author.handle}</span>}
          <time dateTime={message.created_at} title={full.format(at)} className="shrink-0 text-xs text-muted-foreground">
            {clock.format(at)}
          </time>
        </p>
      )}
      {editing && !message.deleted_at ? (
        <EditForm conversation={conversation} message={message} onDone={() => setEditing(false)} />
      ) : (
        <Body message={message} me={me} />
      )}
      {!inThread && replies > 0 && (
        <Link to={`?thread=${message.id}`} className="text-sm font-medium underline-offset-4 hover:underline">
          {replies} {replies === 1 ? 'reply' : 'replies'}
        </Link>
      )}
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
            <span key={i} className={cn('rounded bg-secondary px-0.5 font-medium', mine && 'bg-amber-500/25')}>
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
    <li className="mt-2 px-6 py-1">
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
