import { ChevronDown } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'

import { found, OptionList, OptionSearch, useOptionKeys, type Option } from '@/components/ui/option-list'
import { Popover } from '@/components/ui/popover'
import { cn } from '@/lib/utils'

export type { Option }

/** With more options than these, one types to find one. */
const MANY = 8

interface Props<T extends string | number> {
  id?: string
  'aria-label'?: string
  'aria-describedby'?: string
  /** Without one, or with one that is no option, the placeholder shows. */
  value: T | undefined
  options: Option<T>[]
  placeholder?: string
  disabled?: boolean
  /** How wide it is. */
  className?: string
  onChange: (value: T) => void
}

/** Chooses one of several. */
export function Select<T extends string | number>({
  value,
  options,
  placeholder = 'Choose…',
  className,
  onChange,
  ...props
}: Props<T>) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const list = useId()
  const now = options.find((o) => o.value === value)
  return (
    <div className={cn('w-56 max-w-full', className)}>
      <button
        ref={button}
        type="button"
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? list : undefined}
        className="flex h-8 w-full items-center gap-2 rounded-md border border-input bg-raised px-2.5 text-left text-[13px] outline-none hover:border-faint focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50 aria-expanded:border-ring max-md:h-10 max-md:text-base"
        onClick={() => setOpen(!open)}
        onKeyDown={(e) => {
          if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
          e.preventDefault()
          setOpen(true)
        }}
        {...props}
      >
        <span className={cn('min-w-0 flex-1 truncate', !now && 'text-muted-foreground')}>{now?.label ?? placeholder}</span>
        <ChevronDown className="size-3.5 shrink-0 text-faint" aria-hidden />
      </button>
      {open && (
        <Popover anchor={button} onClose={() => setOpen(false)}>
          <Choices
            id={list}
            label={props['aria-label']}
            value={value}
            options={options}
            onChoose={(o) => {
              setOpen(false)
              button.current?.focus()
              if (o.value !== value) onChange(o.value)
            }}
          />
        </Popover>
      )}
    </div>
  )
}

function Choices<T extends string | number>({
  id,
  label = 'Options',
  value,
  options,
  onChoose,
}: {
  id: string
  label?: string
  value: T | undefined
  options: Option<T>[]
  onChoose: (option: Option<T>) => void
}) {
  const many = options.length > MANY
  const [query, setQuery] = useState('')
  const box = useRef<HTMLDivElement>(null)
  const shown = many ? found(options, query) : options
  const { active, setActive, onKeyDown } = useOptionKeys(
    shown,
    Math.max(
      0,
      options.findIndex((o) => o.value === value),
    ),
    onChoose,
  )

  useEffect(() => box.current?.querySelector<HTMLElement>('input, [role=listbox]')?.focus({ preventScroll: true }), [])

  return (
    <div
      ref={box}
      className="flex min-h-0 flex-col"
      onKeyDown={(e) => {
        onKeyDown(e)
        if (many || e.key.length !== 1 || e.key === ' ' || e.ctrlKey || e.metaKey) return
        const after = [...shown.keys()].map((i) => (active + 1 + i) % shown.length)
        const next = after.find((i) => shown[i]?.label.toLowerCase().startsWith(e.key.toLowerCase()) && !shown[i].disabled)
        if (next !== undefined) setActive(next)
      }}
    >
      {many && (
        <OptionSearch
          list={id}
          active={active}
          label="Search"
          className="-mx-1 -mt-1 mb-1 border-b px-3"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
        />
      )}
      <OptionList
        id={id}
        aria-label={label}
        tabIndex={-1}
        aria-activedescendant={!many && active >= 0 ? `${id}-${active}` : undefined}
        options={shown}
        active={active}
        chosen={(v) => v === value}
        onActive={setActive}
        onChoose={onChoose}
      />
      {shown.length === 0 && <p className="px-2 py-1.5 text-muted-foreground">Nothing by that name.</p>}
    </div>
  )
}
