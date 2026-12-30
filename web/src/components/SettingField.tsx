import { Field } from '@/components/Field'
import { ListInput } from '@/components/ListInput'
import { Switch } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import type { DeclaredSetting } from '@/lib/api'

/**
 * A setting that a program declares. `draft` is what was written and not saved: null goes back to the default, and nothing means untouched.
 * `needs` says who cannot work without it, while it has no value.
 */
export function SettingField({
  setting: s,
  needs,
  problem,
  draft,
  onChange,
}: {
  setting: DeclaredSetting
  needs?: string
  problem?: string
  draft: string | null | undefined
  onChange: (value: string | null | undefined) => void
}) {
  const secret = s.type === 'secret'
  const value = draft === undefined ? s.value : (draft ?? s.default)
  const hints = [s.hint, needs, secret && s.chosen && draft === undefined && 'Saved. It is not shown again.']
  // What has its answers in sight is changed by choosing another.
  const undo = s.chosen && draft === undefined && (secret || (s.value !== s.default && s.type !== 'select' && s.type !== 'boolean'))
  const change = (next: string) => onChange(!secret && next === s.value ? undefined : next)
  return (
    <div className="space-y-1.5">
      <Field label={s.name} hint={hints.filter(Boolean).join(' ') || undefined}>
        {(p) => {
          if (s.type === 'boolean') {
            return (
              <div>
                <Switch label={s.name} checked={value === 'true'} onChange={(on) => change(String(on))} />
              </div>
            )
          }
          if (s.type === 'select') {
            return (
              <Select
                {...p}
                className="w-full"
                value={value}
                placeholder="Choose…"
                options={(s.options ?? []).map((o) => ({ value: o.value, label: o.name }))}
                onChange={change}
              />
            )
          }
          if (s.type === 'list') return <ListInput {...p} label={s.name} value={value} onChange={change} />
          if (s.multiline) {
            return <Textarea {...p} rows={Math.min(16, Math.max(5, value.split('\n').length + 1))} value={value} onChange={(e) => change(e.target.value)} />
          }
          return (
            <Input
              {...p}
              type={secret ? 'password' : s.type}
              autoComplete={secret ? 'new-password' : 'off'}
              spellCheck={false}
              {...(s.type === 'number' && { min: s.min, max: s.max, step: 'any' })}
              placeholder={secret && s.chosen && draft !== null ? '••••••••' : undefined}
              value={secret ? (draft ?? '') : value}
              // An empty secret is one nobody wrote.
              onChange={(e) => (secret && e.target.value === '' ? onChange(undefined) : change(e.target.value))}
            />
          )
        }}
      </Field>
      {problem && draft === undefined && <p className="text-[13px] text-attention">{problem}</p>}
      {undo && (
        <Button type="button" variant="ghost" size="sm" aria-label={`${secret ? 'Remove' : 'Use the default'}: ${s.name}`} onClick={() => onChange(null)}>
          {secret ? 'Remove' : 'Use the default'}
        </Button>
      )}
    </div>
  )
}
