import { Check, Search } from 'lucide-react'
import { useEffect, useRef, useState, type ComponentProps, type KeyboardEvent, type ReactNode } from 'react'

import { matches } from '@/lib/search'
import { cn } from '@/lib/utils'

export interface Option<T extends string | number = string> {
  value: T
  label: string
  /** What choosing it means. */
  hint?: string
  /** Before its label, as a picture. */
  lead?: ReactNode
  /** Also found by this, which is not shown. */
  also?: string
  /** Under which heading it goes. Those of one group come together. */
  group?: string
  disabled?: boolean
}

/** The options that a search leaves. */
export const found = <T extends string | number>(options: Option<T>[], query: string) =>
  options.filter((o) => matches(`${o.label} ${o.also ?? ''}`, query))

/** Moves through options with the keyboard, while the focus stays where one types. */
export function useOptionKeys<T extends string | number>(options: Option<T>[], first: number, onChoose: (option: Option<T>) => void) {
  const [at, setActive] = useState(first)
  const active = Math.min(at, options.length - 1)
  const step = (from: number, by: 1 | -1) => {
    for (let i = from; i >= 0 && i < options.length; i += by) if (!options[i]?.disabled) return setActive(i)
  }
  const onKeyDown = (e: KeyboardEvent) => {
    const typing = e.target instanceof HTMLInputElement
    const chosen = options[active]
    if (e.key === 'ArrowDown') step(active + 1, 1)
    else if (e.key === 'ArrowUp') step(active - 1, -1)
    else if (e.key === 'Home' && !typing) step(0, 1)
    else if (e.key === 'End' && !typing) step(options.length - 1, -1)
    else if (e.key === 'Enter' || (e.key === ' ' && !typing)) {
      if (chosen && !chosen.disabled) onChoose(chosen)
    } else return
    e.preventDefault()
  }
  return { active, setActive, onKeyDown }
}

const idOf = (list: string, i: number) => `${list}-${i}`

/** Where one types to find an option of a list. */
export function OptionSearch({
  list,
  active,
  label,
  className,
  ...props
}: { list: string; active: number; label: string } & ComponentProps<'input'>) {
  return (
    <label className={cn('flex h-9 shrink-0 items-center gap-2 px-2 text-faint finger:h-11', className)}>
      <Search className="size-3.5 shrink-0" aria-hidden />
      <input
        role="combobox"
        aria-expanded
        aria-controls={list}
        aria-activedescendant={active >= 0 ? idOf(list, active) : undefined}
        aria-label={label}
        placeholder={label}
        autoComplete="off"
        spellCheck={false}
        className="min-w-0 flex-1 bg-transparent text-foreground outline-none placeholder:text-faint finger:text-base"
        {...props}
      />
    </label>
  )
}

/** Options one under another, each with what it means. */
export function OptionList<T extends string | number>({
  id,
  options,
  active,
  chosen,
  multiple,
  className,
  onActive,
  onChoose,
  ...props
}: {
  id: string
  options: Option<T>[]
  active: number
  chosen: (value: T) => boolean
  multiple?: boolean
  onActive: (i: number) => void
  onChoose: (option: Option<T>) => void
} & Omit<ComponentProps<'div'>, 'id'>) {
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    box.current?.querySelector(`[id="${idOf(id, active)}"]`)?.scrollIntoView?.({ block: 'nearest' })
  }, [id, active])

  return (
    <div
      ref={box}
      id={id}
      role="listbox"
      aria-multiselectable={multiple}
      className={cn('min-h-0 overflow-y-auto outline-none', className)}
      {...props}
    >
      {options.map((o, i) => {
        const on = chosen(o.value)
        const own = idOf(id, i)
        return (
          <div key={o.value} role="presentation">
            {o.group && o.group !== options[i - 1]?.group && (
              <p className="px-2 pt-2 pb-1 text-xs font-medium text-faint">{o.group}</p>
            )}
            <div
              id={own}
              role="option"
              aria-selected={on}
              aria-disabled={o.disabled}
              aria-labelledby={`${own}-label`}
              aria-describedby={o.hint && `${own}-hint`}
              className={cn(
                'flex min-h-8 cursor-pointer items-center gap-2.5 rounded-md px-2 py-1.5 finger:min-h-11',
                i === active && 'bg-hover',
                o.disabled && 'cursor-default opacity-50',
              )}
              onMouseMove={() => i !== active && !o.disabled && onActive(i)}
              onClick={() => !o.disabled && onChoose(o)}
            >
              {o.lead}
              <span className="min-w-0 flex-1">
                <span id={`${own}-label`} className={cn('block truncate', o.hint && 'font-medium')}>
                  {o.label}
                </span>
                {o.hint && (
                  <span id={`${own}-hint`} className="block text-xs text-muted-foreground finger:text-[13px]">
                    {o.hint}
                  </span>
                )}
              </span>
              <Check className={cn('size-3.5 shrink-0', !on && 'invisible')} aria-hidden />
            </div>
          </div>
        )
      })}
    </div>
  )
}
