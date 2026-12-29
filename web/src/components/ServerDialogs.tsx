import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { JoinWithLink, Received } from '@/components/JoinServer'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { createServer, leaveServer, removeServerMember } from '@/lib/api'
import { greet } from '@/lib/hello'
import { Permission } from '@/lib/permissions'
import { visit } from '@/lib/server'
import { membersKey, useMembers, useServers, type Colleague } from '@/lib/servers'
import { slugify } from '@/lib/slug'

/** The way to another server: one that invited the caller, a new one, or one they have a link to. */
export function OtherServerDialog({ onClose }: { onClose: () => void }) {
  const { mayCreate } = useServers()
  return (
    <Dialog title="Another server" onClose={onClose}>
      <Received />
      {mayCreate && <NewServer />}
      <JoinWithLink />
    </Dialog>
  )
}

function NewServer() {
  const [name, setName] = useState('')
  const create = useMutation({
    mutationFn: () => createServer(name.trim()),
    onSuccess: (s) => {
      greet(s.slug, 'new')
      visit(s.slug)
    },
  })
  return (
    <form
      aria-label="Create a server"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate()
      }}
    >
      <Field
        label="Create a server"
        hint={`Its address will be ${window.location.host}/s/${slugify(name) || '…'}, or a similar one if that is taken. It never changes.`}
      >
        {(props) => (
          <div className="flex gap-2">
            <Input
              {...props}
              required
              maxLength={80}
              placeholder="Your company or project"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <Button type="submit" disabled={!name.trim() || create.isPending || create.isSuccess}>
              {create.isPending ? 'Creating…' : 'Create'}
            </Button>
          </div>
        )}
      </Field>
      <FormError error={create.error} />
    </form>
  )
}

/** Leaves the server of the page: its only owner hands it over, and its last person deletes it. */
export function LeaveDialog({ onClose }: { onClose: () => void }) {
  const { me, can } = useAuth()
  const members = useMembers()
  // A guest owns nothing here, and does not see who else is in the server.
  const known = !!members.data || !can(Permission.TeamRead)
  const [chosen, setChosen] = useState('')
  const name = me?.tenant.name ?? ''
  const others = members.data?.filter((m) => m.user_id !== me?.user.id) ?? []
  const own = members.data?.find((m) => m.user_id === me?.user.id)
  const last = !!members.data && others.length === 0
  const hands = own?.role === 'owner' && !last && !others.some((m) => m.role === 'owner')
  const heir = hands ? chosen || others[0]?.user_id : undefined
  const leave = useMutation({ mutationFn: () => leaveServer(last ? { delete: true } : { heir }), onSuccess: () => visit() })
  return (
    <Dialog
      title={last ? `Delete ${name}` : `Leave ${name}`}
      onClose={onClose}
      actions={
        <Button
          variant="destructive"
          disabled={!known || leave.isPending || leave.isSuccess}
          onClick={() => leave.mutate()}
        >
          {last ? 'Delete server' : hands ? 'Hand over and leave' : 'Leave server'}
        </Button>
      }
    >
      {known ? (
        <p>
          {last
            ? 'You are the only person. If you leave, the server is deleted with its channels, agents and files.'
            : 'Your agents stop working here. What you wrote stays. To come back you need another invitation.'}
        </p>
      ) : (
        members.isPending && <p role="status">Loading…</p>
      )}
      {hands && (
        <Field label="You are the owner. Who takes over?">
          {(props) => (
            <Select
              {...props}
              className="w-full"
              value={heir ?? ''}
              options={others.map((m) => ({ value: m.user_id, label: m.name, also: m.email }))}
              onChange={setChosen}
            />
          )}
        </Field>
      )}
      <FormError error={members.error ?? leave.error} />
    </Dialog>
  )
}

/** Takes someone else out of the server. */
export function RemoveDialog({ person, onClose }: { person: Colleague; onClose: () => void }) {
  const client = useQueryClient()
  const remove = useMutation({
    mutationFn: () => removeServerMember(person.user_id),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: membersKey })
      onClose()
    },
  })
  return (
    <Dialog
      title={`Remove ${person.name}`}
      onClose={onClose}
      actions={
        <Button variant="destructive" disabled={remove.isPending} onClick={() => remove.mutate()}>
          Remove from the server
        </Button>
      }
    >
      <p>They lose access right now, and their agents stop working here. What they wrote stays.</p>
      <FormError error={remove.error} />
    </Dialog>
  )
}
