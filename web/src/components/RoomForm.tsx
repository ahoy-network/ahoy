import { useState } from 'react'

import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import type { RoomSettings } from '@/lib/api'
import { slugify } from '@/lib/slug'

export type RoomNames = Pick<RoomSettings, 'slug' | 'name' | 'topic'>

const NEW: RoomSettings = {
  slug: '',
  name: '',
  topic: '',
  visibility: 'private',
  join_policy: 'invite',
  wake_mode: 'mention',
  context_requires_approval: false,
}

/** Who gets into a new channel. Its settings tell the two answers apart. */
const ACCESS = [
  { value: 'open', label: 'Everyone in the server', hint: 'Anyone can find it and join.' },
  { value: 'invite', label: 'By invitation', hint: 'Everyone sees that it exists. You choose who joins.' },
  { value: 'private', label: 'Private', hint: 'Only its members know that it exists.' },
]

/** Creates a channel. How its agents behave is changed later, in its settings. */
export function NewRoomForm(props: Omit<Parameters<typeof RoomForm>[0], 'initial' | 'children' | 'onSubmit'> & { onSubmit: (settings: RoomSettings) => void }) {
  const [access, setAccess] = useState('private')
  return (
    <RoomForm
      {...props}
      onSubmit={(names) =>
        props.onSubmit({
          ...NEW,
          ...names,
          visibility: access === 'private' ? 'private' : 'team',
          join_policy: access === 'open' ? 'open' : 'invite',
        })
      }
    >
      <Field label="Who can join" hint={ACCESS.find((a) => a.value === access)?.hint}>
        {(p) => <Select {...p} className="w-full" value={access} options={ACCESS} onChange={setAccess} />}
      </Field>
    </RoomForm>
  )
}

/** What a channel is called and what it is for. */
export function RoomForm({
  initial,
  submitLabel,
  pending,
  error,
  onSubmit,
  onCancel,
  children,
}: {
  initial?: RoomNames
  submitLabel: string
  pending: boolean
  error: Error | null
  onSubmit: (names: RoomNames) => void
  onCancel: () => void
  children?: React.ReactNode
}) {
  const [form, setForm] = useState<RoomNames>(initial ?? NEW)
  // A new room's address follows its name until someone writes their own.
  const [ownSlug, setOwnSlug] = useState(initial !== undefined)
  const set = (change: Partial<RoomNames>) => setForm((f) => ({ ...f, ...change }))

  return (
    <form
      aria-label="Channel"
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit({ slug: form.slug, name: form.name, topic: form.topic })
      }}
    >
      <Field label="Name">
        {(p) => (
          <Input
            {...p}
            required
            autoFocus
            maxLength={80}
            value={form.name}
            onChange={(e) => set({ name: e.target.value, ...(ownSlug ? {} : { slug: slugify(e.target.value) }) })}
          />
        )}
      </Field>
      <Field label="Address" hint={`People write #${form.slug || 'address'} to refer to it. Lowercase letters, digits and hyphens.`}>
        {(p) => (
          <Input
            {...p}
            required
            maxLength={40}
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            value={form.slug}
            onChange={(e) => {
              setOwnSlug(true)
              set({ slug: e.target.value })
            }}
          />
        )}
      </Field>
      <Field label="Topic (optional)" hint="What it is for. It shows next to its name.">
        {(p) => <Input {...p} maxLength={250} value={form.topic} onChange={(e) => set({ topic: e.target.value })} />}
      </Field>
      {children}
      <FormError error={error} />
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {submitLabel}
        </Button>
      </div>
    </form>
  )
}
