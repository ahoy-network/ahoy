import { Plus, X } from 'lucide-react'
import { useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

/** Several values, each in a field of its own. `value` has one in each line, and an empty line is one that is still to be written. */
export function ListInput({
  label,
  value,
  onChange,
  ...first
}: {
  label: string
  value: string
  onChange: (value: string) => void
  id: string
  'aria-describedby'?: string
}) {
  const rows = value.split('\n')
  const list = useRef<HTMLUListElement>(null)
  const more = useRef<HTMLButtonElement>(null)
  const [added, setAdded] = useState(false)
  const put = (next: string[]) => onChange(next.join('\n'))
  const add = () => {
    if (rows.at(-1)?.trim() === '') {
      list.current?.querySelector<HTMLInputElement>('li:last-child input')?.focus()
      return
    }
    setAdded(true)
    put([...rows, ''])
  }
  return (
    <div className="space-y-1.5">
      <ul ref={list} className="space-y-1.5">
        {rows.map((row, i) => (
          <li key={i} className="flex items-center gap-1.5">
            <Input
              {...(i === 0 ? first : { 'aria-label': `${label} ${i + 1}` })}
              autoFocus={added && i > 0}
              autoComplete="off"
              spellCheck={false}
              value={row}
              onChange={(e) => put(rows.map((was, at) => (at === i ? e.target.value : was)))}
              onKeyDown={(e) => {
                if (e.key !== 'Enter' || e.nativeEvent.isComposing) return
                e.preventDefault()
                add()
              }}
              onPaste={(e) => {
                const lines = e.clipboardData.getData('text').split(/\r?\n/).filter((l) => l.trim())
                if (lines.length < 2) return
                e.preventDefault()
                put([...rows.slice(0, i), ...(row.trim() ? [row] : []), ...lines, ...rows.slice(i + 1)])
              }}
            />
            {(rows.length > 1 || row !== '') && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={row.trim() ? `Remove ${row}` : 'Remove the empty one'}
                onClick={() => {
                  put(rows.filter((_, at) => at !== i))
                  more.current?.focus()
                }}
              >
                <X />
              </Button>
            )}
          </li>
        ))}
      </ul>
      <Button ref={more} type="button" variant="outline" size="sm" aria-label={`Add another: ${label}`} onClick={add}>
        <Plus />
        Add another
      </Button>
    </div>
  )
}
