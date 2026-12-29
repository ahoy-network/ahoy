import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ServerLogo } from '@/components/Avatar'
import { BotMachine } from '@/components/BotMachine'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Field, FormError } from '@/components/Field'
import { FileRules } from '@/components/FileRules'
import { HandOverBot } from '@/components/HandOverBot'
import { PictureField } from '@/components/PictureField'
import { Section } from '@/components/Section'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import {
  accountKey,
  deleteOwnerless,
  fetchOwnerless,
  fetchOwnerlessBots,
  renameServer,
  transferOwnerless,
  transferOwnerlessBot,
  type OwnerlessRoom,
} from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { nameOf, roomKeys } from '@/lib/rooms'
import { serverPath } from '@/lib/server'

const ownerlessBotsKey = ['workspaces', 'ownerless'] as const

/** The server itself: its name, its logo and its rules. */
export function AdminPage() {
  const { me, can } = useAuth()
  if (!me) return null
  return (
    <div className="space-y-10">
      <Section title="General">
        <div className="space-y-4 rounded-lg border p-4">
        <PictureField kind="team" id={me.tenant.id} label="Logo">
          <ServerLogo id={me.tenant.id} name={me.tenant.name} size={56} />
        </PictureField>
        <Name key={me.tenant.name} current={me.tenant.name} />
        </div>
      </Section>
      <FileRules />
      {can(Permission.RoomAdmin) && <Ownerless />}
      {can(Permission.AdminAccess) && <BotMachine />}
      {can(Permission.AdminAccess) && <OwnerlessBots />}
    </div>
  )
}

function Name({ current }: { current: string }) {
  const client = useQueryClient()
  const { me } = useAuth()
  const [name, setName] = useState(current)
  const save = useMutation({
    mutationFn: () => renameServer(name.trim()),
    onSuccess: () =>
      Promise.all([client.invalidateQueries({ queryKey: ['me'] }), client.invalidateQueries({ queryKey: accountKey })]),
  })
  const changed = !!name.trim() && name.trim() !== current
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (changed) save.mutate()
      }}
    >
      <Field label="Name" hint={`Its address stays ${window.location.host}${serverPath('/', me?.tenant.slug)}.`}>
        {(props) => <Input {...props} className="max-w-sm" required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />}
      </Field>
      {changed && (
        <Button type="submit" size="sm" disabled={save.isPending}>
          {save.isPending ? 'Saving…' : 'Save'}
        </Button>
      )}
      <FormError error={save.error} />
    </form>
  )
}

function Ownerless() {
  const rooms = useQuery({ queryKey: roomKeys.ownerless, queryFn: fetchOwnerless })
  return (
    <Section
      title="Channels without an owner"
      about="Their owner left the server, or is a guest now. Give each one to someone in it, or delete it. You cannot read what is said there, and what you do is recorded."
    >
      {rooms.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {rooms.isError && (
        <div className="space-y-3">
          <FormError error={rooms.error} />
          <Button variant="outline" onClick={() => void rooms.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {rooms.data?.length === 0 && <p className="text-muted-foreground">Every channel has its owner.</p>}
      {!!rooms.data?.length && (
        <ul aria-label="Channels without an owner" className="divide-y rounded-lg border">
          {rooms.data.map((r) => (
            <li key={r.id} className="space-y-3 px-4 py-3">
              <Row room={r} />
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function OwnerlessBots() {
  const client = useQueryClient()
  const bots = useQuery({ queryKey: ownerlessBotsKey, queryFn: fetchOwnerlessBots })
  return (
    <Section
      title="Bots without a person in charge"
      about="Whoever was in charge left the server. Give each bot to someone in it. Its keys stop working, and what you do is recorded."
    >
      {bots.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {bots.isError && (
        <div className="space-y-3">
          <FormError error={bots.error} />
          <Button variant="outline" onClick={() => void bots.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {bots.data?.length === 0 && <p className="text-muted-foreground">Every bot has a person in charge.</p>}
      {!!bots.data?.length && (
        <ul aria-label="Bots without a person in charge" className="divide-y rounded-lg border">
          {bots.data.map((b) => (
            <li key={b.id} className="space-y-3 px-4 py-3">
              <p className="font-medium">
                {b.name || b.handle} <span className="font-normal text-muted-foreground">@{b.handle}</span>
              </p>
              <HandOverBot
                bot={b}
                hand={(user) => transferOwnerlessBot(b.id, user)}
                onDone={() => client.invalidateQueries({ queryKey: ['workspaces'] })}
              />
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function Row({ room }: { room: OwnerlessRoom }) {
  const client = useQueryClient()
  const [next, setNext] = useState('')
  const onSuccess = () => client.invalidateQueries({ queryKey: ['rooms'] })
  const transfer = useMutation({ mutationFn: () => transferOwnerless(room.id, next), onSuccess })
  const remove = useMutation({ mutationFn: () => deleteOwnerless(room.id), onSuccess })
  const busy = transfer.isPending || remove.isPending
  const heir = room.people.find((p) => p.id === next)

  return (
    <>
      <div>
        <p className="flex flex-wrap items-center gap-2 font-medium">
          {room.name} <span className="font-normal text-muted-foreground">#{room.slug}</span>
          <Badge variant="outline">{room.visibility === 'private' ? 'Private' : 'Visible to the server'}</Badge>
        </p>
        <p className="text-sm text-muted-foreground">It was {nameOf(room.owner)}’s.</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {room.people.length > 0 ? (
          <Select
            aria-label={`New owner of ${room.name}`}
            value={next}
            disabled={busy}
            placeholder="Choose a new owner…"
            options={room.people.map((p) => ({ value: p.id, label: nameOf(p), hint: `@${p.handle}`, also: p.handle }))}
            onChange={setNext}
          />
        ) : (
          <p className="text-sm text-muted-foreground">Nobody of the server is left in it.</p>
        )}
        {heir && (
          <ConfirmButton
            key={heir.id}
            label="Make owner"
            question={`Hand the channel over to ${nameOf(heir)}?`}
            disabled={busy}
            onConfirm={() => transfer.mutate()}
          />
        )}
        <ConfirmButton
          danger
          label="Delete channel"
          question="Delete it for everyone? This cannot be undone."
          disabled={busy}
          onConfirm={() => remove.mutate()}
        />
      </div>
      <FormError error={transfer.error ?? remove.error} />
    </>
  )
}
