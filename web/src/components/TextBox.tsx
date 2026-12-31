import { useLayoutEffect, useRef, useState, type RefObject } from 'react'

import type { EditorProps } from '@/components/Editor'
import { editor } from '@/lib/parts'
import { isTouch } from '@/lib/media'
import { cn } from '@/lib/utils'

/** Where one writes Markdown and sees its format. The text is always what was written, marks included. */
export function TextBox(props: EditorProps) {
  const { value: Editor } = editor.useIt()
  const [composing, setComposing] = useState(false)
  const startAt = useRef<number>(undefined)
  // One composes a letter in the box where it began.
  if (Editor && !composing) return <Editor {...props} startAt={startAt} />
  return <Plain {...props} startAt={startAt} onCompose={setComposing} />
}

/** The same box without its editor, which is on its way: one may already write in it, and send. */
function Plain({
  value,
  onWrite,
  onCaret,
  placeholder,
  autoFocus,
  readOnly,
  hidden,
  className,
  'aria-label': label,
  startAt,
  onCompose,
}: EditorProps & { startAt: RefObject<number | undefined>; onCompose: (now: boolean) => void }) {
  const box = useRef<HTMLTextAreaElement>(null)
  // The editor goes on where one was writing.
  useLayoutEffect(() => {
    const el = box.current!
    if (autoFocus) el.focus()
    return () => {
      startAt.current = document.activeElement === el ? el.selectionStart : undefined
    }
  }, [autoFocus, startAt])
  return (
    <div hidden={hidden} className={cn('overflow-hidden', className)}>
      <textarea
        ref={box}
        rows={1}
        aria-label={label}
        placeholder={placeholder}
        readOnly={readOnly}
        value={value}
        // Its room and its letters are those of the editor.
        className="cm-content block field-sizing-content max-h-[inherit] min-h-[inherit] w-full resize-none bg-transparent outline-none placeholder:overflow-hidden placeholder:text-ellipsis placeholder:whitespace-nowrap placeholder:text-faint"
        onChange={(e) => onWrite(e.target.value, e.target.selectionStart)}
        onSelect={(e) => onCaret?.(e.currentTarget.selectionStart)}
        onCompositionStart={() => onCompose(true)}
        onCompositionEnd={() => onCompose(false)}
        onKeyDown={(e) => {
          const { form } = e.currentTarget
          if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing || isTouch() || !form) return
          e.preventDefault()
          form.requestSubmit()
        }}
      />
    </div>
  )
}
