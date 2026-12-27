import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { createWorkspace, fetchWorkspaces, updateWorkspace, type Workspace } from '@/lib/api'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { slugify } from '@/lib/slug'

export function WorkspacesPage() {
  const { can } = useAuth()
  const canWrite = can(Permission.WorkspaceWrite)
  const [open, setOpen] = useState<string>() // a workspace id, or "new"
  const workspaces = usePaged(['workspaces', 'list'], fetchWorkspaces)
  const close = () => setOpen(undefined)

  return (
    <div className="max-w-3xl space-y-6">
      <div className="flex items-start justify-between gap-4">
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold">Workspaces</h1>
          <p className="text-muted-foreground">Each one is an identity of yours that an agent takes in rooms.</p>
        </div>
        {canWrite && open !== 'new' && (
          <Button onClick={() => setOpen('new')}>
            <Plus aria-hidden />
            New workspace
          </Button>
        )}
      </div>
      {open === 'new' && <WorkspaceForm onDone={close} />}
      <PagedList query={workspaces} label="Workspaces" empty="You don’t have any workspace yet.">
        {(w) =>
          open === w.id ? (
            <WorkspaceForm workspace={w} onDone={close} />
          ) : (
            <>
              <div className="min-w-0">
                <p className="truncate font-medium">
                  {w.name} <span className="font-normal text-muted-foreground">{w.handle}</span>
                </p>
                {w.description && <p className="truncate text-sm text-muted-foreground">{w.description}</p>}
              </div>
              {canWrite && (
                <Button variant="outline" size="sm" aria-label={`Edit ${w.name}`} onClick={() => setOpen(w.id)}>
                  Edit
                </Button>
              )}
            </>
          )
        }
      </PagedList>
    </div>
  )
}

/** Creates a workspace, or edits one. The handle is permanent. */
function WorkspaceForm({ workspace, onDone }: { workspace?: Workspace; onDone: () => void }) {
  const client = useQueryClient()
  const [name, setName] = useState(workspace?.name ?? '')
  const [handle, setHandle] = useState<string>() // until written by hand, it follows the name
  const [description, setDescription] = useState(workspace?.description ?? '')
  const save = useMutation({
    mutationFn: () =>
      workspace
        ? updateWorkspace(workspace.id, { name, description })
        : createWorkspace({ handle: handle ?? slugify(name), name, description }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['workspaces'] })
      onDone()
    },
  })

  return (
    <form
      aria-label="Workspace"
      className="w-full space-y-4 rounded-xl border p-4"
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
      <Field label="Description">
        {(p) => <Input {...p} maxLength={500} value={description} onChange={(e) => setDescription(e.target.value)} />}
      </Field>
      <FormError error={save.error} />
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending}>
          {workspace ? 'Save' : 'Create workspace'}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
