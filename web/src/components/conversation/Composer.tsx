import { useQuery } from '@tanstack/react-query'
import { ALargeSmall, ArrowUp, Bot, Paperclip, RotateCw, X } from 'lucide-react'
import { useId, useRef, useState, useSyncExternalStore, type KeyboardEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'

import { useAuth } from '@/auth/context'
import { FileIcon } from '@/components/Files'
import { FormatBar } from '@/components/FormatBar'
import { Preview, PreviewButton } from '@/components/Preview'
import { Button } from '@/components/ui/button'
import { fetchEveryMember, type RoomMember } from '@/lib/api'
import type { Conversation } from '@/lib/conversation'
import { MAX_FILES, sizeText, useFilePolicy, type Attachment } from '@/lib/files'
import { mentionAt, suggest } from '@/lib/mentions'
import { useFormatBar, usePreview } from '@/lib/preview'
import { nameOf, roomKeys } from '@/lib/rooms'
import { cn } from '@/lib/utils'
import { composes, onBreakKey, onFormatKey, onPasteLink, sends } from '@/lib/writing'

const MAX = 16_000 // characters, as the server counts them

/**
 * Where one writes to a room or a thread. Enter sends and Shift+Enter breaks the
 * line; in a block of code, and on a phone, Enter breaks it too.
 */
export function Composer({
  conversation,
  thread,
  label,
  hint,
}: {
  conversation: Conversation
  thread?: string
  label: string
  /** What will become of what is written, said before it is sent. */
  hint?: ReactNode
}) {
  const { me } = useAuth()
  const { room, drafts } = conversation
  const place = thread ?? ''
  const members = useQuery({ queryKey: roomKeys.everyMember(room), queryFn: () => fetchEveryMember(room) })
  const listId = useId()
  const input = useRef<HTMLTextAreaElement>(null)
  const [text, setText] = useState(() => drafts.get(place) ?? '')
  const [caret, setCaret] = useState(text.length)
  const [picked, setPicked] = useState(0)
  const [dismissed, setDismissed] = useState<number | null>(null)

  const typing = mentionAt(text, caret)
  const others = (members.data ?? []).filter((m) => m.kind === 'agent' || m.user_id !== me?.user.id)
  const options = typing && typing.start !== dismissed ? suggest(others, typing.query) : []
  const active = options[Math.min(picked, options.length - 1)]
  const length = [...text.trim()].length
  const attached = conversation.attached(place)
  const files = useSyncExternalStore(attached.subscribe, attached.snapshot)
  const policy = useFilePolicy().data
  const chooser = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const [tooMany, setTooMany] = useState(false)
  const [bar, setBar] = useFormatBar()
  const preview = usePreview(text)
  const empty = length === 0 && files.length === 0
  const blocked = empty || length > MAX || files.some((f) => !f.ready)

  const attach = (chosen: File[]) => {
    const room = MAX_FILES - files.length
    setTooMany(chosen.length > room)
    attached.add(chosen.slice(0, room))
    input.current?.focus()
  }
  const hasFiles = (from: DataTransfer | null) => !!policy?.people && !!from?.types.includes('Files')

  const write = (next: string, at: number) => {
    drafts.set(place, next)
    setText(next)
    setCaret(at)
    setPicked(0)
  }
  const send = () => {
    if (blocked) return
    conversation.send(text.trim(), thread, attached.take())
    setTooMany(false)
    flushSync(() => write('', 0)) // so that the text box is back from a preview
    setDismissed(null)
    input.current?.focus()
  }
  const complete = (member: RoomMember) => {
    if (!typing) return
    const rest = text.slice(caret)
    const head = `${text.slice(0, typing.start)}@${member.handle}${rest.startsWith(' ') ? '' : ' '}`
    flushSync(() => write(head + rest, head.length))
    input.current?.focus()
    input.current?.setSelectionRange(head.length, head.length)
  }
  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (composes(e)) return
    if (active) {
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key]
      if (step) {
        e.preventDefault()
        setPicked((options.indexOf(active) + step + options.length) % options.length)
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        setDismissed(typing?.start ?? null)
        return
      }
      if ((e.key === 'Enter' && !e.shiftKey) || e.key === 'Tab') {
        e.preventDefault()
        complete(active)
        return
      }
    }
    if (sends(e)) {
      e.preventDefault()
      send()
    } else if (e.key === 'Enter') onBreakKey(e)
    else onFormatKey(e)
  }

  return (
    <form
      className="relative mx-auto w-full max-w-[840px] px-3 pt-2 pb-3 sm:px-5 sm:pb-4"
      onSubmit={(e) => {
        e.preventDefault()
        send()
      }}
      onDragOver={(e) => {
        if (!hasFiles(e.dataTransfer)) return
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false)
      }}
      onDrop={(e) => {
        setOver(false)
        if (!hasFiles(e.dataTransfer)) return
        e.preventDefault()
        attach([...e.dataTransfer.files])
      }}
    >
      {active && (
        <ul
          id={listId}
          role="listbox"
          aria-label="People and agents to mention"
          className="absolute inset-x-5 bottom-full z-10 mb-1 rounded-lg bg-card p-1 text-[13px] shadow-overlay"
        >
          {options.map((m, i) => (
            <li
              key={m.id}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={m === active}
              className={cn(
                'flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5',
                m === active && 'bg-accent',
              )}
              // Before the text box loses the focus.
              onMouseDown={(e) => {
                e.preventDefault()
                complete(m)
              }}
            >
              {m.kind === 'agent' && <Bot className="size-4 shrink-0 text-muted-foreground" aria-hidden />}
              <span className="truncate font-medium">{nameOf(m)}</span>
              <span className="truncate text-muted-foreground">@{m.handle}</span>
            </li>
          ))}
        </ul>
      )}
      {hint}
      {files.length > 0 && (
        <ul aria-label="Files to send" className="mb-2 flex flex-wrap gap-2">
          {files.map((f) => (
            <Chosen
              key={f.key}
              file={f}
              onRetry={() => attached.retry(f.key)}
              onRemove={() => attached.remove(f.key)}
            />
          ))}
        </ul>
      )}
      <div
        className={cn(
          'rounded-lg border border-input bg-raised p-1.5 focus-within:border-faint',
          over && 'border-ring bg-link-soft',
        )}
      >
        {bar && <FormatBar input={input} disabled={preview.on} />}
        <div className="flex items-end gap-0.5">
          {policy?.people && (
            <>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label="Attach files"
                title={`Up to ${sizeText(policy.max_bytes)} each`}
                disabled={files.length >= MAX_FILES}
                onClick={() => chooser.current?.click()}
              >
                <Paperclip aria-hidden />
              </Button>
              <input
                ref={chooser}
                type="file"
                multiple
                hidden
                aria-label="Files"
                onChange={(e) => {
                  const chosen = [...(e.target.files ?? [])]
                  e.target.value = '' // so that choosing the same file again counts
                  attach(chosen)
                }}
              />
            </>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label="Formatting"
            aria-pressed={bar}
            title={bar ? 'Hide formatting' : 'Show formatting'}
            className={cn(bar && 'bg-selected text-foreground')}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => setBar(!bar)}
          >
            <ALargeSmall aria-hidden />
          </Button>
          {preview.on && (
            <Preview text={text} mentions={members.data} className="max-h-60 min-w-0 flex-1 px-1.5 py-1" />
          )}
          <textarea
            ref={input}
            rows={1}
            hidden={preview.on}
            aria-label={label}
            placeholder={label}
            aria-autocomplete="list"
            aria-controls={active && listId}
            aria-activedescendant={active && `${listId}-${options.indexOf(active)}`}
            className="field-sizing-content max-h-60 min-h-7 min-w-0 flex-1 resize-none bg-transparent px-1.5 py-1 text-sm leading-[21px] placeholder:truncate outline-none max-md:min-h-10 max-md:py-2.5 placeholder:text-faint focus-visible:outline-none"
            value={text}
            onChange={(e) => write(e.target.value, e.target.selectionStart)}
            onSelect={(e) => setCaret(e.currentTarget.selectionStart)}
            onKeyDown={onKeyDown}
            onPaste={(e) => {
              if (onPasteLink(e)) return
              // Copied text may bring a picture of itself.
              if (!hasFiles(e.clipboardData) || e.clipboardData.getData('text/plain')) return
              e.preventDefault()
              attach([...e.clipboardData.files])
            }}
          />
          <PreviewButton preview={preview} input={input} icon />
          <Button type="submit" size="icon" aria-label="Send" className="ml-1" disabled={blocked}>
            <ArrowUp aria-hidden />
          </Button>
        </div>
      </div>
      {tooMany && (
        <p role="alert" className="mt-1 text-sm text-destructive">
          A message can have up to {MAX_FILES} files. The rest were left out.
        </p>
      )}
      {length > MAX && (
        <p role="alert" className="mt-1 text-sm text-destructive">
          Too long by {(length - MAX).toLocaleString()} characters.
        </p>
      )}
    </form>
  )
}

/** A file of the message being written, and how much of it has arrived. */
function Chosen({ file: f, onRetry, onRemove }: { file: Attachment; onRetry: () => void; onRemove: () => void }) {
  const { name, size } = f.file
  return (
    <li className="flex max-w-full items-center gap-2 rounded-lg border bg-card py-1 pr-1 pl-2.5">
      <FileIcon name={name} />
      <span className="min-w-0">
        <span className="block max-w-56 truncate text-[13px] font-medium">{name}</span>
        {f.error ? (
          <span role="alert" className="block max-w-72 text-xs text-destructive">
            {f.error.message}
          </span>
        ) : (
          <span className="block text-xs text-faint tabular-nums">
            {f.ready ? sizeText(size) : `Uploading… ${size ? Math.floor((f.sent / size) * 100) : 0}%`}
          </span>
        )}
      </span>
      {f.error && (
        <Button type="button" variant="ghost" size="icon" aria-label={`Try again: ${name}`} onClick={onRetry}>
          <RotateCw aria-hidden />
        </Button>
      )}
      <Button type="button" variant="ghost" size="icon" aria-label={`Remove ${name}`} onClick={onRemove}>
        <X aria-hidden />
      </Button>
    </li>
  )
}
