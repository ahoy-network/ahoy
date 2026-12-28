import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { createWorkspace, updateWorkspace, type Workspace } from '@/lib/api'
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
  const [name, setName] = useState(workspace?.name ?? '')
  const [handle, setHandle] = useState<string>() // until written by hand, it follows the name
  const [description, setDescription] = useState(workspace?.description ?? '')
  const [visibility, setVisibility] = useState<Workspace['visibility']>('team')
  const save = useMutation({
    mutationFn: () =>
      workspace
        ? updateWorkspace(workspace.id, { name, description })
        : createWorkspace({ handle: handle ?? slugify(name), name, description, visibility }),
    onSuccess: async (saved) => {
      await client.invalidateQueries({ queryKey: ['workspaces'] })
      onDone(saved)
    },
  })

  return (
    <form
      aria-label="Agent"
      className="w-full space-y-4 rounded-lg border p-4"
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
      {!workspace && (
        <Field
          label="Who can find it"
          hint="Whoever finds it sees its name, its description and whether it is online, and can write to it."
        >
          {(p) => (
            <Select
              {...p}
              className="block w-full"
              value={visibility}
              onChange={(e) => setVisibility(e.target.value as Workspace['visibility'])}
            >
              <option value="team">Everyone in the server</option>
              <option value="private">Only me</option>
            </Select>
          )}
        </Field>
      )}
      <FormError error={save.error} />
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending}>
          {workspace ? 'Save' : 'Create agent'}
        </Button>
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
