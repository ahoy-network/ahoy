import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { Avatar } from '@/components/Avatar'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Row, Rows, SelectRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { found, OptionList, OptionSearch, useOptionKeys, type Option as Choice } from '@/components/ui/option-list'
import type { Option } from '@/components/ui/select'
import { useEveryone } from '@/lib/agents'
import { fetchRoomCreation, saveRoomCreation, type RoomCreation } from '@/lib/api'
import { useMembers } from '@/lib/servers'
import { useTouch } from '@/lib/media'
import { nameOf, roomKeys } from '@/lib/rooms'

const WHO: Option<RoomCreation['who']>[] = [
  { value: 'everyone', label: 'Everyone', hint: 'Every member can. Guests cannot.' },
  { value: 'chosen', label: 'Admins and people you choose', hint: 'The owner, the admins and the people below.' },
  { value: 'admins', label: 'Only admins', hint: 'The owner and the admins.' },
]

/** Who creates channels in the server. */
export function ChannelRules() {
  const client = useQueryClient()
  const rule = useQuery({ queryKey: roomKeys.creation, queryFn: fetchRoomCreation })
  const people = useEveryone()
  const save = useMutation({
    mutationFn: saveRoomCreation,
    onSuccess: (saved) => {
      client.setQueryData(roomKeys.creation, saved)
      return client.invalidateQueries({ queryKey: roomKeys.mayCreate })
    },
  })
  const [choosing, setChoosing] = useState(false)
  const r = rule.data
  const names = r?.people.map((id) => people.data?.find((p) => p.id === id)).flatMap((p) => (p ? [nameOf(p)] : []))

  return (
    <Section title="Channels">
      {r && (
        <Rows label="Channels">
          <SelectRow
            title="Who can create channels"
            value={r.who}
            options={WHO}
            disabled={save.isPending}
            onChange={(who) => save.mutate({ ...r, who })}
          />
          {r.who === 'chosen' && (
            <Row title="People you chose" hint={names?.length ? names.join(', ') : 'Nobody yet, so only admins can.'}>
              <Button variant="outline" size="sm" disabled={save.isPending} onClick={() => setChoosing(true)}>
                Choose people
              </Button>
            </Row>
          )}
        </Rows>
      )}
      <FormError error={rule.error ?? (choosing ? null : save.error)} />
      {r && choosing && (
        <ChoosePeople
          chosen={r.people}
          saving={save.isPending}
          error={save.error}
          onSave={(ids) => save.mutate({ ...r, people: ids }, { onSuccess: () => setChoosing(false) })}
          onClose={() => {
            setChoosing(false)
            save.reset()
          }}
        />
      )}
    </Section>
  )
}

function ChoosePeople({
  chosen: before,
  saving,
  error,
  onSave,
  onClose,
}: {
  chosen: string[]
  saving: boolean
  error: Error | null
  onSave: (ids: string[]) => void
  onClose: () => void
}) {
  const list = useId()
  const touch = useTouch()
  const people = useEveryone()
  const members = useMembers()
  const [query, setQuery] = useState('')
  const [chosen, setChosen] = useState(before)
  // Administrators always can, and guests never.
  const admins = new Set(members.data?.filter((m) => m.role === 'owner' || m.role === 'admin').map((m) => m.user_id))
  const options: Choice[] = (people.data ?? [])
    .filter((p) => !p.guest && !admins.has(p.id))
    .map((p) => ({ value: p.id, label: nameOf(p), hint: `@${p.handle}`, also: p.handle, lead: <Avatar user={p.id} name={nameOf(p)} size={28} /> }))
  const shown = found(options, query)
  const { active, setActive, onKeyDown } = useOptionKeys(shown, 0, toggle)
  function toggle({ value }: Choice) {
    setChosen((now) => (now.includes(value) ? now.filter((id) => id !== value) : [...now, value]))
  }
  const pending = people.isPending || members.isPending

  return (
    <Dialog
      title="Who can create channels"
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={saving} onClick={() => onSave(chosen)}>
            {saving ? 'Saving…' : 'Save'}
          </Button>
        </>
      }
    >
      <p className="text-[13px] text-muted-foreground">The owner and the admins always can, so they are not in this list.</p>
      <div className="space-y-2" onKeyDown={onKeyDown}>
        <OptionSearch
          // The keyboard of a phone would cover the list.
          autoFocus={!touch}
          list={list}
          active={active}
          label="Search people"
          className="rounded-md border border-input bg-raised px-2.5 focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
        />
        {!pending && shown.length > 0 ? (
          <OptionList
            id={list}
            multiple
            aria-label="People who can create channels"
            className="-mx-2 h-64 max-h-[40dvh]"
            options={shown}
            active={active}
            chosen={(id) => chosen.includes(id)}
            onActive={setActive}
            onChoose={toggle}
          />
        ) : (
          <p role="status" className="h-64 max-h-[40dvh] py-2 text-muted-foreground">
            {pending ? 'Loading…' : query ? 'Nobody by that name.' : 'Everyone in the server is an admin or a guest.'}
          </p>
        )}
      </div>
      <FormError error={error ?? people.error ?? members.error} />
    </Dialog>
  )
}
