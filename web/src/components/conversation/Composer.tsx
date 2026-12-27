import { useQuery } from '@tanstack/react-query'
import { Bot, SendHorizontal } from 'lucide-react'
import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'

import { useAuth } from '@/auth/context'
import { Button } from '@/components/ui/button'
import { fetchEveryMember, type RoomMember } from '@/lib/api'
import type { Conversation } from '@/lib/conversation'
import { mentionAt, suggest } from '@/lib/mentions'
import { nameOf, roomKeys } from '@/lib/rooms'
import { cn } from '@/lib/utils'

const MAX = 16_000 // characters, as the server counts them

/** Where one writes to a room or a thread. Enter sends; Shift+Enter breaks the line. */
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

  const write = (next: string, at: number) => {
    drafts.set(place, next)
    setText(next)
    setCaret(at)
    setPicked(0)
  }
  const send = () => {
    if (length === 0 || length > MAX) return
    conversation.send(text.trim(), thread)
    write('', 0)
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
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return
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
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      send()
    }
  }

  return (
    <form
      className="relative mx-auto w-full max-w-[868px] px-3 pt-1 pb-3 sm:px-6 sm:pb-4"
      onSubmit={(e) => {
        e.preventDefault()
        send()
      }}
    >
      {active && (
        <ul
          id={listId}
          role="listbox"
          aria-label="People and agents to mention"
          className="absolute inset-x-6 bottom-full z-10 mb-1 rounded-md border bg-card py-1 text-sm shadow-md"
        >
          {options.map((m, i) => (
            <li
              key={m.id}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={m === active}
              className={cn('flex cursor-pointer items-center gap-2 px-3 py-1.5', m === active && 'bg-accent')}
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
      <div className="flex items-end gap-2 rounded-xl border bg-raised p-2 pl-3 shadow-xs focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/30">
        <textarea
          ref={input}
          rows={1}
          aria-label={label}
          placeholder={label}
          aria-autocomplete="list"
          aria-controls={active && listId}
          aria-activedescendant={active && `${listId}-${options.indexOf(active)}`}
          className="field-sizing-content max-h-60 min-h-9 min-w-0 flex-1 resize-none bg-transparent py-1.5 text-sm outline-none placeholder:text-faint focus-visible:outline-none"
          value={text}
          onChange={(e) => write(e.target.value, e.target.selectionStart)}
          onSelect={(e) => setCaret(e.currentTarget.selectionStart)}
          onKeyDown={onKeyDown}
        />
        <Button type="submit" size="icon" aria-label="Send" disabled={length === 0 || length > MAX}>
          <SendHorizontal aria-hidden />
        </Button>
      </div>
      {length > MAX && (
        <p role="alert" className="mt-1 text-sm text-destructive">
          Too long by {(length - MAX).toLocaleString()} characters.
        </p>
      )}
    </form>
  )
}
