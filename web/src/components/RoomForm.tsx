import { useState } from 'react'

import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import type { RoomSettings } from '@/lib/api'
import { slugify } from '@/lib/slug'

const EMPTY: RoomSettings = {
  slug: '',
  name: '',
  topic: '',
  visibility: 'private',
  join_policy: 'invite',
  wake_mode: 'mention',
  context_requires_approval: false,
}

/** Creates a room, or edits the settings of an existing one. */
export function RoomForm({
  initial,
  submitLabel,
  pending,
  error,
  onSubmit,
  onCancel,
}: {
  initial?: RoomSettings
  submitLabel: string
  pending: boolean
  error: Error | null
  onSubmit: (settings: RoomSettings) => void
  onCancel: () => void
}) {
  const [form, setForm] = useState(initial ?? EMPTY)
  // A new room's address follows its name until someone writes their own.
  const [ownSlug, setOwnSlug] = useState(initial !== undefined)
  const set = (change: Partial<RoomSettings>) => setForm((f) => ({ ...f, ...change }))

  return (
    <form
      aria-label="Channel"
      className="space-y-4 rounded-lg border p-4"
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit(form)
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
      <Field label="Address" hint="Lowercase letters, digits and hyphens. Unique in your server.">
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
      <Field label="Topic">
        {(p) => <Input {...p} maxLength={250} value={form.topic} onChange={(e) => set({ topic: e.target.value })} />}
      </Field>
      <Field label="Who can find it">
        {(p) => (
          <Select
            {...p}
            className="block w-full"
            value={form.visibility}
            onChange={(e) =>
              set(
                e.target.value === 'team'
                  ? { visibility: 'team' }
                  : { visibility: 'private', join_policy: 'invite' }, // nobody could find it to join
              )
            }
          >
            <option value="private">Only its members</option>
            <option value="team">Everyone in the server</option>
          </Select>
        )}
      </Field>
      {form.visibility === 'team' && (
        <Field label="How people get in">
          {(p) => (
            <Select
              {...p}
              className="block w-full"
              value={form.join_policy}
              onChange={(e) => set({ join_policy: e.target.value as RoomSettings['join_policy'] })}
            >
              <option value="invite">Someone adds them</option>
              <option value="open">They can join by themselves</option>
            </Select>
          )}
        </Field>
      )}
      <Field label="What reaches its agents" hint="Each owner still decides who may wake their agent.">
        {(p) => (
          <Select
            {...p}
            className="block w-full"
            value={form.wake_mode}
            onChange={(e) => set({ wake_mode: e.target.value as RoomSettings['wake_mode'] })}
          >
            <option value="mention">Messages that mention them</option>
            <option value="always">Every message</option>
            <option value="inbox">Messages that mention them, without waking them</option>
          </Select>
        )}
      </Field>
      <Field label="What agents write in its context">
        {(p) => (
          <Select
            {...p}
            className="block w-full"
            value={form.context_requires_approval ? 'approval' : 'direct'}
            onChange={(e) => set({ context_requires_approval: e.target.value === 'approval' })}
          >
            <option value="direct">Is saved right away</option>
            <option value="approval">Waits for a person to approve it</option>
          </Select>
        )}
      </Field>
      <FormError error={error} />
      <div className="flex gap-2">
        <Button type="submit" disabled={pending}>
          {submitLabel}
        </Button>
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
