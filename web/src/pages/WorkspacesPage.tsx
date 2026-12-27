import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { WorkspaceKeys } from '@/components/WorkspaceKeys'
import { createWorkspace, fetchWorkspaces, updateWorkspace, type AgentSession, type WakePolicy, type Workspace } from '@/lib/api'
import { useAgentSessions } from '@/lib/agentSessions'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { slugify } from '@/lib/slug'

export function WorkspacesPage() {
  const { can } = useAuth()
  const canWrite = can(Permission.WorkspaceWrite)
  const [params, setParams] = useSearchParams()
  const [editing, setEditing] = useState<string>()
  const workspaces = usePaged(['workspaces', 'list'], fetchWorkspaces)
  const sessions = useAgentSessions()
  // Creating is in the address, so the sidebar can open it.
  const open = params.has('new') ? 'new' : editing
  const setOpen = (id: string) => (id === 'new' ? setParams({ new: '1' }, { replace: true }) : setEditing(id))
  const close = () => {
    setEditing(undefined)
    if (params.has('new')) setParams({}, { replace: true })
  }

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
            <Entry
              workspace={w}
              canWrite={canWrite}
              presence={sessions.data && <Presence session={sessions.data.find((s) => s.workspace_id === w.id)} />}
              onEdit={() => setOpen(w.id)}
            />
          )
        }
      </PagedList>
    </div>
  )
}

const WAKERS: Record<WakePolicy, string> = {
  anyone: 'Anyone in its rooms',
  people: 'Only people, not other agents',
  owner: 'Only me',
  approval: 'Whoever I approve, message by message',
}

const VIEWERS: Record<Workspace['visibility'], string> = {
  team: 'Everyone in the team',
  private: 'Only me',
  contacts: 'My contacts',
  public: 'Anyone',
}

function Presence({ session }: { session?: AgentSession }) {
  if (!session?.online) return <Badge variant="outline">Offline</Badge>
  return <Badge variant="secondary">{session.tool ? `Online · ${session.tool}` : 'Online'}</Badge>
}

interface EntryProps {
  workspace: Workspace
  canWrite: boolean
  /** Absent while it is not known. */
  presence?: ReactNode
  onEdit: () => void
}

function Entry({ workspace: w, canWrite, presence, onEdit }: EntryProps) {
  const client = useQueryClient()
  const pause = useMutation({
    mutationFn: () => updateWorkspace(w.id, { paused: !w.paused }),
    onSuccess: () => client.invalidateQueries({ queryKey: ['workspaces'] }),
  })
  const verb = w.paused ? 'Resume' : 'Pause'
  const [keys, showKeys] = useState(false)

  return (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-2">
          <span className="truncate font-medium">{w.name}</span>
          <span className="truncate text-muted-foreground">{w.handle}</span>
          {presence}
          {w.paused && <Badge variant="outline">Paused</Badge>}
        </p>
        {w.description && <p className="truncate text-sm text-muted-foreground">{w.description}</p>}
        <p className="text-sm text-muted-foreground">Can find it: {VIEWERS[w.visibility]}</p>
        <p className="text-sm text-muted-foreground">Can wake it: {WAKERS[w.wake_policy]}</p>
        <FormError error={pause.error} />
      </div>
      <div className="flex gap-2">
        <Button asChild variant="outline" size="sm">
          <Link to={`/workspaces/${w.id}/context`} aria-label={`Context of ${w.name}`}>
            Context
          </Link>
        </Button>
        <Button
          variant="outline"
          size="sm"
          aria-label={`Keys of ${w.name}`}
          aria-expanded={keys}
          onClick={() => showKeys(!keys)}
        >
          Keys
        </Button>
        {canWrite && (
          <>
            <Button
              variant="outline"
              size="sm"
              aria-label={`${verb} ${w.name}`}
              disabled={pause.isPending}
              onClick={() => pause.mutate()}
            >
              {verb}
            </Button>
            <Button variant="outline" size="sm" aria-label={`Edit ${w.name}`} onClick={onEdit}>
              Edit
            </Button>
          </>
        )}
      </div>
      {keys && <WorkspaceKeys workspace={w} canWrite={canWrite} />}
    </>
  )
}

/** Creates a workspace, or edits one. The handle is permanent. */
function WorkspaceForm({ workspace, onDone }: { workspace?: Workspace; onDone: () => void }) {
  const client = useQueryClient()
  const [name, setName] = useState(workspace?.name ?? '')
  const [handle, setHandle] = useState<string>() // until written by hand, it follows the name
  const [description, setDescription] = useState(workspace?.description ?? '')
  const [wakePolicy, setWakePolicy] = useState(workspace?.wake_policy ?? 'anyone')
  const [visibility, setVisibility] = useState(workspace?.visibility ?? 'team')
  const save = useMutation({
    mutationFn: () =>
      workspace
        ? updateWorkspace(workspace.id, { name, description, visibility, wake_policy: wakePolicy })
        : createWorkspace({ handle: handle ?? slugify(name), name, description, visibility }),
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
            {Object.entries(VIEWERS)
              .filter(([v]) => v === 'team' || v === 'private' || v === workspace?.visibility)
              .map(([v, label]) => (
                <option key={v} value={v}>
                  {label}
                </option>
              ))}
          </Select>
        )}
      </Field>
      {workspace && (
        <Field label="Who can wake it" hint="Everything else it is sent stays in its inbox.">
          {(p) => (
            <Select
              {...p}
              className="block w-full"
              value={wakePolicy}
              onChange={(e) => setWakePolicy(e.target.value as WakePolicy)}
            >
              {Object.entries(WAKERS).map(([policy, label]) => (
                <option key={policy} value={policy}>
                  {label}
                </option>
              ))}
            </Select>
          )}
        </Field>
      )}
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
