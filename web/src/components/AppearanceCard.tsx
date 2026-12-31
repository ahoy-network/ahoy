import { Check } from 'lucide-react'

import { FormError } from '@/components/Field'
import { Rows, SelectRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { useChooseTheme } from '@/lib/appearance'
import { chooseMode, useChosenMode, useMode, useTheme, type Mode } from '@/lib/theme'
import { coloursOf, themeOf, THEMES, type Theme } from '@/lib/themes'
import { cn } from '@/lib/utils'

/** How Ahoy looks for the caller: the theme, and light or dark. */
export function AppearanceCard() {
  const mode = useMode()
  const chosen = useChosenMode()
  const theme = themeOf(useTheme())
  const choose = useChooseTheme()
  return (
    <Section title="Appearance">
      <fieldset>
        <legend className="mb-2 text-[13px] text-muted-foreground">Theme, for you on every device.</legend>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
          {THEMES.map((t) => (
            <label key={t.id} className="group relative cursor-pointer">
              <input
                type="radio"
                name="theme"
                className="peer sr-only"
                checked={t === theme}
                onChange={() => choose.mutate(t.id)}
              />
              <Sample theme={t} mode={mode} />
              <span className="mt-1.5 flex items-center gap-1.5 px-0.5 font-medium">
                {t.name}
                {t === theme && <Check aria-hidden className="size-4" />}
              </span>
            </label>
          ))}
        </div>
      </fieldset>
      <FormError error={choose.error} />
      <Rows label="Appearance">
        <SelectRow<Mode | 'system'>
          title="Light or dark"
          hint="On this device."
          value={chosen ?? 'system'}
          options={[
            { value: 'system', label: 'As the device' },
            { value: 'light', label: 'Light' },
            { value: 'dark', label: 'Dark' },
          ]}
          onChange={(next) => chooseMode(next === 'system' ? null : next)}
        />
      </Rows>
    </Section>
  )
}

/** A small Ahoy with the colours of a theme. */
function Sample({ theme, mode }: { theme: Theme; mode: Mode }) {
  const c = coloursOf(theme[mode], mode === 'dark')
  const line = 'block h-1.5 rounded-full'
  return (
    <span
      aria-hidden
      className={cn(
        'flex h-[84px] overflow-hidden rounded-lg border outline-offset-2 group-has-checked:outline-2 group-has-checked:outline-primary',
        'group-has-focus-visible:outline-2 group-has-focus-visible:outline-ring',
      )}
      style={{ background: c['--bg-main'], borderColor: c['--line-strong'] }}
    >
      <span className="flex w-1/3 flex-col gap-1.5 p-2" style={{ background: c['--bg-app'] }}>
        <i className={cn(line, 'w-4/5')} style={{ background: c['--fg-muted'] }} />
        <i className={cn(line, 'w-full')} style={{ background: c['--ink'] }} />
        <i className={cn(line, 'w-3/5')} style={{ background: c['--fg-muted'] }} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-1.5 p-2">
        <i className={cn(line, 'w-2/5')} style={{ background: c['--fg'] }} />
        <i className={cn(line, 'w-11/12')} style={{ background: c['--fg-faint'] }} />
        <i className={cn(line, 'w-3/5')} style={{ background: c['--link'] }} />
        <span className="mt-auto flex items-center gap-1">
          {(['--online', '--attention-dot', '--danger'] as const).map((n) => (
            <i key={n} className="size-2 rounded-full" style={{ background: c[n] }} />
          ))}
          <i className="ml-auto h-4 w-8 rounded" style={{ background: c['--ink'] }} />
        </span>
      </span>
    </span>
  )
}
