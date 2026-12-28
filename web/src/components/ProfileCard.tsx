import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { Avatar } from '@/components/Avatar'
import { Field, FormError } from '@/components/Field'
import { PictureField } from '@/components/PictureField'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { changeProfile, type Person, type Profile } from '@/lib/api'
import { isMissing, myPersonKey, useMyPerson } from '@/lib/people'

/** What the caller says of themselves to the server. */
export function ProfileCard() {
  const person = useMyPerson()
  return (
    <Card>
      <CardHeader>
        <CardTitle>Profile</CardTitle>
        <CardDescription>What everyone in the server sees of you.</CardDescription>
      </CardHeader>
      <CardContent>
        {person.isPending && <p className="text-muted-foreground">Loading…</p>}
        {person.isError && (
          <p role="alert">
            {isMissing(person.error)
              ? 'You don’t have a profile yet. Sign out and in again to get one.'
              : person.error.message}
          </p>
        )}
        {person.data && <ProfileForm person={person.data} />}
      </CardContent>
    </Card>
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
          <Field label="Role">{(p) => <Input {...p} placeholder="What you do" {...text('title', 80)} />}</Field>
          <Field label="City">{(p) => <Input {...p} {...text('location', 80)} />}</Field>
          <Field label="Time zone">
            {(p) => (
              <Select {...p} className="w-full" value={value.timezone} onChange={(e) => set({ timezone: e.target.value })}>
                <option value="">Not set</option>
                {zones(value.timezone).map((z) => (
                  <option key={z} value={z}>
                    {z.replaceAll('_', ' ')}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        </div>
        <Field label="Status">
          {(p) => <Input {...p} placeholder="What you are up to" {...text('status', 100)} />}
        </Field>
        <Field label="About you">
          {(p) => (
            <textarea
              {...p}
              rows={3}
              maxLength={500}
              className="block w-full rounded-md border border-input bg-raised px-2.5 py-1.5 text-sm outline-none max-md:text-base focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50"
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
