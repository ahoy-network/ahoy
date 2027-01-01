import type { EditorView } from '@codemirror/view'
import {
  Bold,
  Code,
  Italic,
  Link,
  List,
  ListOrdered,
  SquareCode,
  Strikethrough,
  TextQuote,
  type LucideIcon,
} from 'lucide-react'
import type { RefObject } from 'react'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { apply, boxOf, format, keysOf, type Format } from '@/lib/writing'

const FORMATS: [Format, string, LucideIcon][] = [
  ['bold', 'Bold', Bold],
  ['italic', 'Italic', Italic],
  ['strike', 'Strikethrough', Strikethrough],
  ['link', 'Link', Link],
  ['list', 'List', List],
  ['numbers', 'Numbered list', ListOrdered],
  ['quote', 'Quote', TextQuote],
  ['code', 'Code', Code],
  ['block', 'Block of code', SquareCode],
]

/** Gives a format to what is selected in a text box. */
export function FormatBar({
  input,
  disabled,
  className,
}: {
  input: RefObject<EditorView | null>
  disabled?: boolean
  className?: string
}) {
  return (
    <div role="group" aria-label="Format" className={cn('flex gap-0.5 overflow-x-auto', className)}>
      {FORMATS.map(([as, name, Icon]) => (
        <Button
          key={as}
          type="button"
          variant="ghost"
          size="icon"
          aria-label={name}
          title={`${name} (${keysOf(as)})`}
          disabled={disabled}
          // The text box keeps the focus, and with it the keyboard of a phone.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => {
            if (input.current) apply(input.current, format(boxOf(input.current), as))
          }}
        >
          <Icon aria-hidden />
        </Button>
      ))}
    </div>
  )
}
