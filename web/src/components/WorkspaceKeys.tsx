import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  createWorkspaceKey,
  fetchWorkspaceKeys,
  revokeWorkspaceKey,
  type IssuedKey,
  type Workspace,
  type WorkspaceKey,
} from '@/lib/api'
import { usePaged } from '@/lib/paged'

const when = (iso: string) => new Date(iso).toLocaleString()

/** The keys an agent connects to this workspace with. A secret is shown once, when it is made. */
export function WorkspaceKeys({ workspace, canWrite }: { workspace: Workspace; canWrite: boolean }) {
  const client = useQueryClient()
  const queryKey = ['workspaces', workspace.id, 'keys']
  const keys = usePaged(queryKey, (offset) => fetchWorkspaceKeys(workspace.id, offset))
  const [name, setName] = useState('')
  const [issued, setIssued] = useState<IssuedKey>()
  const create = useMutation({
    mutationFn: () => createWorkspaceKey(workspace.id, name),
    onSuccess: async (key) => {
      setIssued(key)
      setName('')
      await client.invalidateQueries({ queryKey })
    },
  })

  return (
    <section aria-label={`Keys of ${workspace.name}`} className="w-full basis-full space-y-3 border-t pt-3">
      <p className="text-sm text-muted-foreground">
        An agent connects with a key and speaks as this workspace, for you. It can do nothing you cannot.
      </p>
      {issued && <NewSecret issued={issued} onDone={() => setIssued(undefined)} />}
      {canWrite && (
        <form
          aria-label="New key"
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate()
          }}
        >
          <Field label="Key name">
            {(p) => (
              <Input
                {...p}
                required
                maxLength={80}
                placeholder="Laptop"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            )}
          </Field>
          <Button type="submit" size="sm" disabled={create.isPending}>
            Create key
          </Button>
        </form>
      )}
      <FormError error={create.error} />
      <PagedList query={keys} label="Keys" empty="No keys yet.">
        {(key) => <Entry workspace={workspace} item={key} canWrite={canWrite} queryKey={queryKey} />}
      </PagedList>
    </section>
  )
}

/** The only time a secret is on screen. */
function NewSecret({ issued, onDone }: { issued: IssuedKey; onDone: () => void }) {
  const [copied, setCopied] = useState(false)
  return (
    <div role="status" className="space-y-2 rounded-lg border border-primary p-3">
      <p className="text-sm font-medium">Copy the key for {issued.name} now. It is not shown again.</p>
      <code className="block break-all rounded bg-muted p-2 text-sm">{issued.secret}</code>
      <div className="flex gap-2">
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            void navigator.clipboard.writeText(issued.secret).then(() => setCopied(true))
          }}
        >
          {copied ? 'Copied' : 'Copy'}
        </Button>
        <Button size="sm" variant="ghost" onClick={onDone}>
          I have copied it
        </Button>
      </div>
    </div>
  )
}

function Entry({
  workspace,
  item,
  canWrite,
  queryKey,
}: {
  workspace: Workspace
  item: WorkspaceKey
  canWrite: boolean
  queryKey: string[]
}) {
  const client = useQueryClient()
  const revoke = useMutation({
    mutationFn: () => revokeWorkspaceKey(workspace.id, item.id),
    onSuccess: () => client.invalidateQueries({ queryKey }),
  })
  return (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-2">
          <span className="truncate font-medium">{item.name}</span>
          <span className="text-muted-foreground">…{item.hint}</span>
          {item.revoked_at && <Badge variant="outline">Revoked</Badge>}
        </p>
        <p className="text-sm text-muted-foreground">
          Created {when(item.created_at)} · {item.last_used_at ? `last used ${when(item.last_used_at)}` : 'never used'}
        </p>
        <FormError error={revoke.error} />
      </div>
      {canWrite && !item.revoked_at && (
        <ConfirmButton
          label={`Revoke ${item.name}`}
          question="Revoke this key? Whoever holds it stops connecting."
          disabled={revoke.isPending}
          onConfirm={() => revoke.mutate()}
        />
      )}
    </>
  )
}
