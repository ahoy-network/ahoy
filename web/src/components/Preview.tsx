import type { EditorView } from '@codemirror/view'
import { Eye, Pencil } from 'lucide-react'
import type { RefObject } from 'react'
import { flushSync } from 'react-dom'

import { Markdown } from '@/components/Markdown'
import { Button } from '@/components/ui/button'
import type { Mention } from '@/lib/api'
import type { PreviewState } from '@/lib/preview'
import { cn } from '@/lib/utils'

/** A text being written, as others will see it. */
export function Preview({ text, mentions, className }: { text: string; mentions?: Mention[]; className?: string }) {
  return (
    <div role="region" aria-label="Preview" tabIndex={0} className={cn('overflow-y-auto', className)}>
      <Markdown text={text.trim()} mentions={mentions} />
    </div>
  )
}

/** Goes from writing to the preview and back. It is there when they differ. */
export function PreviewButton({
  preview: { offered, on, set },
  input,
  icon,
}: {
  preview: PreviewState
  /** Where one writes, to go back to it. */
  input: RefObject<EditorView | null>
  icon?: boolean
}) {
  if (!offered) return null
  const label = on ? 'Keep writing' : 'Preview'
  return (
    <Button
      type="button"
      variant="ghost"
      size={icon ? 'icon' : 'sm'}
      aria-label={icon ? label : undefined}
      title={icon ? label : undefined}
      onClick={() => {
        flushSync(() => set(!on))
        if (on) input.current?.focus()
      }}
    >
      {icon ? on ? <Pencil aria-hidden /> : <Eye aria-hidden /> : label}
    </Button>
  )
}
