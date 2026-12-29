import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { InviteButton } from '@/components/InviteDialog'
import { Section } from '@/components/Section'
import { RemoveDialog } from '@/components/ServerDialogs'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Menu } from '@/components/ui/menu'
import { Segmented } from '@/components/ui/segmented'
import { Select } from '@/components/ui/select'
import { changeServerRole, type ServerRole } from '@/lib/api'
import { membersKey, ROLE, SERVER_ROLES, useMembers, type Colleague } from '@/lib/servers'
import { matches } from '@/lib/search'

/** Who is in the server and as what. */
export function ServerMembersPage() {
  const { me } = useAuth()
  const members = useMembers()
  const [removing, setRemoving] = useState<Colleague>()
  const [query, setQuery] = useState('')
  const [shown, setShown] = useState<'all' | 'guests'>('all')
  const guests = members.data?.filter((m) => m.role === 'guest').length ?? 0
  const found = members.data?.filter(
    (m) => (shown === 'all' || guests === 0 || m.role === 'guest') && matches(`${m.name} ${m.email} ${m.title}`, query),
  )
  return (
    <Section title="Members" count={members.data?.length} actions={<InviteButton />}>
      {members.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {members.error && (
        <div className="space-y-3">
          <FormError error={members.error} />
          <Button variant="outline" onClick={() => void members.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {members.data && members.data.length > 8 && (
        <Input
          type="search"
          aria-label="Search members"
          placeholder="Search members"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      )}
      {guests > 0 && (
        <Segmented
          label="Which members"
          value={shown}
          options={[
            { value: 'all', label: 'Everyone' },
            { value: 'guests', label: `Guests ${guests}` },
          ]}
          onChange={setShown}
        />
      )}
      {found?.length === 0 && <p className="text-muted-foreground">Nobody by that name.</p>}
      {!!found?.length && (
        <ul aria-label="Members" className="divide-y rounded-lg border">
          {found.map((m) => (
            <Member key={m.user_id} person={m} mine={m.user_id === me?.user.id} onRemove={() => setRemoving(m)} />
          ))}
        </ul>
      )}
      {removing && <RemoveDialog person={removing} onClose={() => setRemoving(undefined)} />}
    </Section>
  )
}

function Member({ person, mine, onRemove }: { person: Colleague; mine: boolean; onRemove: () => void }) {
  const client = useQueryClient()
  const [limiting, setLimiting] = useState(false)
  const change = useMutation({
    mutationFn: (role: ServerRole) => changeServerRole(person.user_id, role),
    onSuccess: () => setLimiting(false),
    onSettled: () => client.invalidateQueries({ queryKey: membersKey }),
  })
  return (
    <li aria-label={person.name} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5">
      <Avatar user={person.user_id} name={person.name} size={32} />
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2">
          <span className="truncate font-medium">{person.name}</span>
          {mine && <Badge variant="secondary">You</Badge>}
        </p>
        <p className="truncate text-[13px] text-muted-foreground">{person.title || person.email}</p>
      </div>
      {person.manageable ? (
        <>
          <Select
            aria-label={`Role of ${person.name}`}
            value={change.isPending ? change.variables : SERVER_ROLES.find((r) => r.value === person.role)?.value}
            disabled={change.isPending}
            className="w-28"
            placeholder={ROLE[person.role]}
            options={SERVER_ROLES}
            onChange={(role) => (role === 'guest' ? setLimiting(true) : change.mutate(role))}
          />
          <Menu label={`More about ${person.name}`} items={[{ label: 'Remove from server…', danger: true, onSelect: onRemove }]} />
        </>
      ) : (
        <span className="text-[13px] text-muted-foreground">{ROLE[person.role]}</span>
      )}
      {limiting && (
        <ConfirmDialog
          title={`Make ${person.name} a guest`}
          action="Make guest"
          pending={change.isPending}
          error={change.error}
          onConfirm={() => change.mutate('guest')}
          onClose={() => {
            setLimiting(false)
            change.reset()
          }}
        >
          They keep the channels they are in and see nothing else of the server. They no longer manage any channel: the ones
          they own wait for an administrator in the server settings.
        </ConfirmDialog>
      )}
      {change.error && !limiting && (
        <div className="w-full">
          <FormError error={change.error} />
        </div>
      )}
    </li>
  )
}
