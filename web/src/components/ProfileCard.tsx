import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { Section } from '@/components/Section'
import { Avatar } from '@/components/Avatar'
import { Field, FormError } from '@/components/Field'
import { PictureField } from '@/components/PictureField'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { changeProfile, type Person, type Profile } from '@/lib/api'
import { isMissing, myPersonKey, useMyPerson } from '@/lib/people'

/** What the caller says of themselves to the server. */
export function ProfileCard() {
  const person = useMyPerson()
  return (
    <Section title="Profile" about="What everyone in the server sees of you.">
        {person.isPending && <p className="text-muted-foreground">Loading…</p>}
        {person.isError && (
          <p role="alert">
            {isMissing(person.error)
              ? 'You don’t have a profile yet. Sign out and in again to get one.'
              : person.error.message}
          </p>
        )}
        {person.data && <ProfileForm person={person.data} />}
    </Section>
  )
}

const here = Intl.DateTimeFormat().resolvedOptions().timeZone

/** The zones to choose from, always with the one already chosen. */
const zones = (chosen: string) => [...new Set([chosen, here, ...Intl.supportedValuesOf('timeZone')])].filter(Boolean).sort()

const pick = ({ name, title, status, location, timezone, about }: Person): Profile => ({
  name,
  title,
  status,
  location,
  timezone,
  about,
})

function ProfileForm({ person }: { person: Person }) {
  const client = useQueryClient()
  const saved = pick(person)
  const [draft, setDraft] = useState<Partial<Profile>>({}) // only what was touched, so a change from elsewhere shows
  const value = { ...saved, ...draft }
  const save = useMutation({
    mutationFn: changeProfile,
    onSuccess: (updated) => {
      client.setQueryData(myPersonKey, updated)
      setDraft({})
      return client.invalidateQueries({ queryKey: ['people', 'list'] })
    },
  })
  const set = (change: Partial<Profile>) => {
    setDraft((d) => ({ ...d, ...change }))
    save.reset()
  }
  const text = (field: Exclude<keyof Profile, 'timezone' | 'about'>, max: number) => ({
    maxLength: max,
    value: value[field],
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => set({ [field]: e.target.value }),
  })
  const same = (Object.keys(saved) as (keyof Profile)[]).every((k) => saved[k] === value[k])

  return (
    <div className="space-y-5">
      <PictureField kind="person" id={person.id} label="Your picture">
        <Avatar user={person.id} name={person.name || person.handle} size={64} />
      </PictureField>
      <form
        aria-label="Profile"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate(value)
        }}
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Name">{(p) => <Input {...p} required {...text('name', 80)} />}</Field>
          <Field label="Job title">{(p) => <Input {...p} placeholder="What you do" {...text('title', 80)} />}</Field>
          <Field label="City">{(p) => <Input {...p} {...text('location', 80)} />}</Field>
          <Field label="Time zone">
            {(p) => (
              <Select
                {...p}
                className="w-full"
                value={value.timezone}
                options={[{ value: '', label: 'Not set' }, ...zones(value.timezone).map((z) => ({ value: z, label: z.replaceAll('_', ' ') }))]}
                onChange={(timezone) => set({ timezone })}
              />
            )}
          </Field>
        </div>
        <Field label="Status">
          {(p) => <Input {...p} placeholder="What you are up to" {...text('status', 100)} />}
        </Field>
        <Field label="About you">
          {(p) => (
            <Textarea
              {...p}
              rows={3}
              maxLength={500}
              value={value.about}
              onChange={(e) => set({ about: e.target.value })}
            />
          )}
        </Field>
        <FormError error={save.error} />
        <div className="flex items-center gap-3">
          <Button type="submit" disabled={save.isPending || same}>
            Save profile
          </Button>
          <p role="status" className="text-[13px] text-muted-foreground">
            {save.isSuccess ? 'Saved.' : ''}
          </p>
        </div>
      </form>
    </div>
  )
}
