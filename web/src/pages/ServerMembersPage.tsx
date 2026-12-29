import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { FormError } from '@/components/Field'
import { InviteButton } from '@/components/InviteDialog'
import { RemoveDialog } from '@/components/ServerDialogs'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { changeServerRole, type ServerRole } from '@/lib/api'
import { membersKey, ROLE, useMembers, type Colleague } from '@/lib/servers'

/** Who is in the server and as what. */
export function ServerMembersPage() {
  const { me } = useAuth()
  const members = useMembers()
  const [removing, setRemoving] = useState<Colleague>()
  return (
    <section aria-labelledby="server-members" className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <h2 id="server-members" className="font-semibold">
          Members {members.data && <span className="font-normal text-muted-foreground">{members.data.length}</span>}
        </h2>
        <InviteButton />
      </div>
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
      {members.data && (
        <ul aria-label="Members" className="divide-y rounded-lg border">
          {members.data.map((m) => (
            <Member key={m.user_id} person={m} mine={m.user_id === me?.user.id} onRemove={() => setRemoving(m)} />
          ))}
        </ul>
      )}
      {removing && <RemoveDialog person={removing} onClose={() => setRemoving(undefined)} />}
    </section>
  )
}

function Member({ person, mine, onRemove }: { person: Colleague; mine: boolean; onRemove: () => void }) {
  const client = useQueryClient()
  const change = useMutation({
    mutationFn: (role: ServerRole) => changeServerRole(person.user_id, role),
    onSettled: () => client.invalidateQueries({ queryKey: membersKey }),
  })
  return (
    <li aria-label={person.name} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5">
      <Avatar user={person.user_id} name={person.name} size={32} />
      <div className="min-w-0 flex-1 max-sm:basis-[calc(100%-44px)]">
        <p className="truncate font-medium">
          {person.name} {mine && <span className="font-normal text-muted-foreground">(you)</span>}
        </p>
        <p className="truncate text-[13px] text-muted-foreground">{person.title || person.email}</p>
      </div>
      {person.manageable ? (
        <>
          <Select
            aria-label={`Role of ${person.name}`}
            value={change.isPending ? change.variables : person.role}
            disabled={change.isPending}
            className="max-sm:ml-11"
            onChange={(e) => change.mutate(e.target.value as ServerRole)}
          >
            {person.role !== 'member' && person.role !== 'admin' && (
              <option value={person.role} disabled>
                {ROLE[person.role]}
              </option>
            )}
            <option value="member">{ROLE.member}</option>
            <option value="admin">{ROLE.admin}</option>
          </Select>
          <Button variant="ghost" size="sm" aria-label={`Remove ${person.name}…`} onClick={onRemove}>
            Remove…
          </Button>
        </>
      ) : (
        <span className="text-[13px] text-muted-foreground max-sm:ml-11">{ROLE[person.role]}</span>
      )}
      {change.error && (
        <div className="w-full">
          <FormError error={change.error} />
        </div>
      )}
    </li>
  )
}
