import type { EditorView } from '@codemirror/view'
import { useQuery } from '@tanstack/react-query'
import { ALargeSmall, ArrowUp, Bot, RotateCw, X } from 'lucide-react'
import { useCallback, useId, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { flushSync } from 'react-dom'

import { useAuth } from '@/auth/context'
import { AttachButton } from '@/components/conversation/AttachButton'
import { FileIcon } from '@/components/Files'
import { FormatBar } from '@/components/FormatBar'
import { Preview, PreviewButton } from '@/components/Preview'
import { TextBox } from '@/components/TextBox'
import { Button } from '@/components/ui/button'
import { fetchEveryMember, type RoomMember } from '@/lib/api'
import type { Conversation } from '@/lib/conversation'
import { MAX_FILES, sizeText, useFilePolicy, type Attachment } from '@/lib/files'
import { mentionAt, suggest } from '@/lib/mentions'
import { useFormatBar, usePreview } from '@/lib/preview'
import { nameOf, roomKeys } from '@/lib/rooms'
import { cn } from '@/lib/utils'
import { apply, sends } from '@/lib/writing'

const MAX = 16_000 // characters, as the server counts them

/**
 * Where one writes to a room or a thread. Enter sends and Shift+Enter breaks the
 * line; in a block of code, and on a phone, Enter breaks it too. With a finger it is
 * one line until one writes; then the text has the whole width, and the buttons go under it.
 */
export function Composer({
  conversation,
  thread,
  label,
  hint,
  outside,
  busy,
}: {
  conversation: Conversation
  thread?: string
  label: string
  /** What will become of what is written, said before it is sent. */
  hint?: ReactNode
  /** Who is outside of Ahoy in the thread. What is sent as always is only for the team. */
  outside?: string
  /** The caller's own agent, when it is working and may be told something before it ends. */
  busy?: string
}) {
  const { me } = useAuth()
  const { room, drafts } = conversation
  const place = thread ?? ''
  const members = useQuery({ queryKey: roomKeys.everyMember(room), queryFn: () => fetchEveryMember(room) })
  const listId = useId()
  const input = useRef<EditorView>(null)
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
  const [over, setOver] = useState(false)
  const [tooMany, setTooMany] = useState(false)
  const [bar, setBar] = useFormatBar()
  const preview = usePreview(text)
  const empty = length === 0 && files.length === 0
  const [focused, setFocused] = useState(false)
  const open = focused || !empty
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
  const send = (how?: { outside?: boolean; steer?: boolean }) => {
    if (blocked) return
    conversation.send(text.trim(), thread, attached.take(), how)
    setTooMany(false)
    flushSync(() => write('', 0)) // so that the text box is back from a preview
    setDismissed(null)
    input.current?.focus()
  }
  const complete = (member: RoomMember) => {
    if (!typing) return
    const rest = text.slice(caret)
    const insert = `@${member.handle}${rest.startsWith(' ') ? '' : ' '}`
    const at = typing.start + insert.length
    if (input.current) apply(input.current, { from: typing.start, to: caret, insert, select: [at, at] })
  }
  const onKey = (e: KeyboardEvent, view: EditorView): boolean => {
    if (active) {
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key]
      if (step) {
        setPicked((options.indexOf(active) + step + options.length) % options.length)
        return true
      }
      if (e.key === 'Escape') {
        setDismissed(typing?.start ?? null)
        return true
      }
      if ((e.key === 'Enter' && !e.shiftKey) || e.key === 'Tab') {
        complete(active)
        return true
      }
    }
    if (!sends(e, view)) return false
    send()
    return true
  }

  return (
    <form
      className="relative mx-auto w-full max-w-[840px] px-3 pt-2 pb-3 sm:px-5 sm:pb-4 short:pt-1 short:pb-2 in-data-keyboard:pt-1! in-data-keyboard:pb-1.5!"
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
          'rounded-lg border border-input bg-raised p-1.5 focus-within:border-faint finger:rounded-[24px] finger:border-transparent finger:bg-sunk finger:p-1',
          over && 'border-ring bg-link-soft',
        )}
        // A button keeps the keyboard open, and so nothing moves under the finger.
        onMouseDown={(e) => {
          if (!(e.target as Element).closest('.cm-content, [role=region]')) e.preventDefault()
        }}
        onFocus={(e) => {
          // What opens over the page, to attach a file, is in here too, and one is not writing in it.
          if (!e.target.closest('dialog')) setFocused(true)
        }}
        onBlur={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget)) setFocused(false)
        }}
      >
        <div className="flex flex-wrap items-end gap-x-0.5">
          {bar && (
            <FormatBar
              input={input}
              disabled={preview.on}
              className={cn(
                'mb-1 basis-full border-b pb-1 finger:order-1 finger:mb-0 finger:min-w-0 finger:flex-1 finger:border-b-0 finger:pb-0',
                !open && 'finger:hidden',
              )}
            />
          )}
          {policy?.people && (
            <AttachButton
              title={`Up to ${sizeText(policy.max_bytes)} each`}
              disabled={files.length >= MAX_FILES}
              className={cn('finger:rounded-full', bar && open && 'finger:hidden')}
              onChoose={attach}
            />
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label="Formatting"
            aria-pressed={bar}
            title={bar ? 'Hide formatting' : 'Show formatting'}
            className={cn('finger:rounded-full', bar && 'bg-selected text-foreground', !open && 'finger:hidden')}
            onClick={() => setBar(!bar)}
          >
            <ALargeSmall aria-hidden />
          </Button>
          {preview.on && (
            <Preview text={text} mentions={members.data} className="max-h-60 min-w-0 flex-1 px-1.5 py-1 finger:-order-1 finger:basis-full finger:px-3 finger:py-2 in-data-tight:max-h-24" />
          )}
          <TextBox
            ref={input}
            hidden={preview.on}
            aria-label={label}
            placeholder={label}
            aria-autocomplete="list"
            aria-controls={active && listId}
            aria-activedescendant={active && `${listId}-${options.indexOf(active)}`}
            className={cn(
              'max-h-60 min-w-0 flex-1 text-[15px] leading-[22px] finger:leading-[1.35] in-data-tight:max-h-24 [&_.cm-content]:px-1.5! [&_.cm-content]:py-1! finger:[&_.cm-content]:py-2!',
              open && 'finger:-order-1 finger:basis-full',
              (open || !policy?.people) && 'finger:[&_.cm-content]:px-3!',
            )}
            value={text}
            mentions={members.data}
            onWrite={write}
            onCaret={setCaret}
            onKey={onKey}
            onPaste={(e) => {
              // Copied text may bring a picture of itself.
              if (!hasFiles(e.clipboardData) || e.clipboardData?.getData('text/plain')) return false
              attach([...(e.clipboardData?.files ?? [])])
              return true
            }}
          />
          <span className="contents finger:order-1 finger:ml-auto finger:flex">
            <PreviewButton preview={preview} input={input} icon />
          </span>
          <Button
            type="submit"
            size="icon"
            variant={outside ? 'outline' : undefined}
            aria-label={outside ? 'Send to your team' : 'Send'}
            title={outside && 'Only your team reads it'}
            className={cn(
              'ml-1 finger:order-1 finger:rounded-full',
              blocked && !outside && 'finger:bg-transparent finger:text-muted-foreground',
              !open && 'finger:hidden',
            )}
            disabled={blocked}
          >
            <ArrowUp aria-hidden />
          </Button>
        </div>
        {outside && (
          <div className="mt-1.5 flex items-center gap-2 border-t pt-1.5 pl-1.5">
            <p className="min-w-0 flex-1 text-xs text-faint">Enter writes only to your team.</p>
            <Button type="button" size="sm" className="max-w-[60%]" disabled={blocked} onClick={() => send({ outside: true })}>
              <span className="truncate">Send to {outside}</span>
            </Button>
          </div>
        )}
        {busy && !empty && (
          <div className="mt-1.5 flex items-center gap-2 border-t pt-1.5 pl-1.5">
            <p className="min-w-0 flex-1 text-xs text-faint">{busy} is working. What you send waits until it finishes.</p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              title="It reads it now, in the middle of its work"
              disabled={blocked}
              onClick={() => send({ steer: true })}
            >
              Send now
            </Button>
          </div>
        )}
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

/** A file of the message being written, and how much of it has arrived. A picture is seen before it goes. */
function Chosen({ file: f, onRetry, onRemove }: { file: Attachment; onRetry: () => void; onRemove: () => void }) {
  const { name, size } = f.file
  const picture = DRAWN.test(f.file.type)
  return (
    <li className={cn('flex max-w-full items-center gap-2 rounded-lg border bg-card py-1 pr-1', picture ? 'pl-1' : 'pl-2.5')}>
      {picture ? <Thumbnail file={f.file} dim={!f.ready} /> : <FileIcon name={name} />}
      <span className="min-w-0">
        <span className={cn('block max-w-56 truncate text-[13px] font-medium', picture && 'max-w-36')}>{name}</span>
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

const DRAWN = /^image\/(png|jpeg|gif|webp)$/

function Thumbnail({ file, dim }: { file: File; dim: boolean }) {
  const draw = useCallback(
    (img: HTMLImageElement) => {
      const url = URL.createObjectURL(file)
      img.src = url
      return () => URL.revokeObjectURL(url)
    },
    [file],
  )
  return <img ref={draw} alt="" className={cn('size-16 shrink-0 rounded-md bg-sunk object-cover', dim && 'opacity-60')} />
}
