import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { createWorkspace, updateWorkspace, type Workspace } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { slugify } from '@/lib/slug'

/** Creates an agent's workspace, or renames one. The handle is permanent. */
export function WorkspaceForm({
  workspace,
  onDone,
  onCancel,
}: {
  workspace?: Workspace
  onDone: (saved: Workspace) => void
  onCancel: () => void
}) {
  const client = useQueryClient()
  const member = useAuth().can(Permission.TeamRead) // the agent of a guest is only found in their channels
  const [name, setName] = useState(workspace?.name ?? '')
  const [handle, setHandle] = useState<string>() // until written by hand, it follows the name
  const [description, setDescription] = useState(workspace?.description ?? '')
  const [visibility, setVisibility] = useState<Workspace['visibility']>('team')
  const [how, setHow] = useState<'mine' | 'bot'>('mine')
  const save = useMutation({
    mutationFn: () =>
      workspace
        ? updateWorkspace(workspace.id, { name, description })
        : createWorkspace({ handle: handle ?? slugify(name), name, description, visibility, bot: how === 'bot' }),
    onSuccess: async (saved) => {
      await client.invalidateQueries({ queryKey: ['workspaces'] })
      onDone(saved)
    },
  })

  return (
    <form
      aria-label="Agent"
      className="w-full space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <Field label="Name">
        {(p) => (
          <Input {...p} required autoFocus maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
        )}
      </Field>
      {!workspace && (
        <Field label="Handle" hint="How others mention this agent, after your own handle. It cannot be changed later.">
          {(p) => (
            <Input
              {...p}
              required
              maxLength={40}
              autoCapitalize="none"
              autoComplete="off"
              spellCheck={false}
              value={handle ?? slugify(name)}
              onChange={(e) => setHandle(e.target.value)}
            />
          )}
        </Field>
      )}
      <Field label="Description" hint="What it does. Whoever sees the agent reads this.">
        {(p) => <Input {...p} maxLength={500} value={description} onChange={(e) => setDescription(e.target.value)} />}
      </Field>
      {!workspace && member && (
        <Field
          label="Who can use it"
          hint="They see its name, its description and whether it is online, and can write to it. In its settings you can keep it to yourself."
        >
          {(p) => (
            <Select<Workspace['visibility']>
              {...p}
              className="w-full"
              value={visibility}
              options={[
                { value: 'team', label: 'Everyone in the server' },
                { value: 'private', label: 'People in its channels' },
              ]}
              onChange={setVisibility}
            />
          )}
        </Field>
      )}
      {!workspace && (
        <Field
          label="How it works"
          hint={
            how === 'bot'
              ? 'It signs its own messages, and you are in charge of it. This cannot be changed later.'
              : 'What it says in channels is signed by you, with its name. This cannot be changed later.'
          }
        >
          {(p) => (
            <Select<'mine' | 'bot'>
              {...p}
              className="w-full"
              value={how}
              options={[
                { value: 'mine', label: 'With me: it is my agent' },
                { value: 'bot', label: 'By itself: it is a bot' },
              ]}
              onChange={setHow}
            />
          )}
        </Field>
      )}
      <FormError error={save.error} />
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={save.isPending}>
          {workspace ? 'Save' : 'Create agent'}
        </Button>
      </div>
    </form>
  )
}
