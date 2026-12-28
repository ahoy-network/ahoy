import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ContextView } from '@/components/context/ContextView'
import { OwnAgentHeader } from '@/components/conversation/Header'
import { ConversationView } from '@/components/conversation/ConversationView'
import { FormError } from '@/components/Field'
import { InboxList } from '@/components/InboxList'
import { Page } from '@/components/Page'
import { PictureField } from '@/components/PictureField'
import { Row, Rows, Switch } from '@/components/Rows'
import { Tabs } from '@/components/Tabs'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { WorkspaceForm } from '@/components/WorkspaceForm'
import { WorkspaceKeys } from '@/components/WorkspaceKeys'
import { ApiError, fetchRoom, fetchWorkspace, openDM, updateWorkspace, type AgentFiles, type Room, type WakePolicy, type Workspace } from '@/lib/api'
import { useDeleteAgent, useTeamAgents } from '@/lib/agents'
import { AGENT_FILES, stricter, useFilePolicy } from '@/lib/files'
import { Permission } from '@/lib/permissions'
import { roomKeys } from '@/lib/rooms'

const workspaceKey = (id: string) => ['workspaces', 'detail', id] as const

/** The conversation with an agent of the caller's, opened the first time it is asked for. */
export function AgentPage() {
  const { id = '' } = useParams()
  // Kept out of the rooms' keys: a notice about rooms must not open it again.
  const opened = useQuery({ queryKey: ['agent-dm', id], queryFn: () => openDM({ workspace_id: id }), staleTime: Infinity })

  if (opened.data) return <Opened dm={opened.data} agent={id} />
  return <Failed query={opened} />
}

/** Everything one of the caller's agents was sent, and why it did not wake when it did not. */
export function AgentInboxPage() {
  return (
    <OwnAgent>
      {(w) => (
        <>
          <div className="mb-6 space-y-1">
            <h2 className="text-base font-semibold">Inbox of {w.name || w.handle}</h2>
            <p className="text-muted-foreground">
              Everything it was sent, and why it did not wake when it did not. Only you see it.
            </p>
          </div>
          <InboxList agent={w.id} />
        </>
      )}
    </OwnAgent>
  )
}

/** How one of the caller's agents connects, who wakes it and what it carries. */
export function AgentSettingsPage() {
  return <OwnAgent>{(w) => <Settings key={w.id} workspace={w} />}</OwnAgent>
}

/** Where a new agent is made. */
export function NewAgentPage() {
  const navigate = useNavigate()
  return (
    <Page title="New agent">
      <p className="mb-5 text-muted-foreground">
        An identity of yours that an agent takes in channels. Connect it from your agent, or with a key.
      </p>
      <WorkspaceForm
        onDone={(w) => void navigate(`/agents/${w.id}/settings`)}
        onCancel={() => void navigate(-1)}
      />
    </Page>
  )
}

function AgentTabs({ id }: { id: string }) {
  const path = `/agents/${id}`
  return (
    <Tabs
      label="Agent"
      tabs={[
        { to: path, label: 'Session' },
        { to: `${path}/inbox`, label: 'Inbox' },
        { to: `${path}/settings`, label: 'Settings' },
      ]}
    />
  )
}

function Opened({ dm, agent }: { dm: Room; agent: string }) {
  const me = useAuth().me?.user.id
  const room = useQuery({ queryKey: roomKeys.detail(dm.id), queryFn: () => fetchRoom(dm.id), initialData: dm })
  const mine = room.data.with?.some((m) => m.workspace_id === agent && m.user_id === me)
  return <ConversationView key={dm.id} room={room.data} tabs={mine && <AgentTabs id={agent} />} />
}

/** A view of one of the caller's agents besides its conversation. */
function OwnAgent({ children }: { children: (w: Workspace) => ReactNode }) {
  const { id = '' } = useParams()
  const { can } = useAuth()
  const workspace = useQuery({ queryKey: workspaceKey(id), queryFn: () => fetchWorkspace(id) })
  const agents = useTeamAgents(can(Permission.RoomRead))
  const w = workspace.data

  if (!w) return <Failed query={workspace} />
  return (
    <div className="flex h-full flex-col">
      <OwnAgentHeader workspace={w} agent={agents.data?.find((a) => a.id === id)} tabs={<AgentTabs id={id} />} />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[760px] px-5 pt-6 pb-12">{children(w)}</div>
      </div>
    </div>
  )
}

function Failed({ query }: { query: { isPending: boolean; error: Error | null; refetch: () => unknown } }) {
  const missing = query.error instanceof ApiError && query.error.status === 404
  if (query.isPending) {
    return (
      <p role="status" className="p-5 text-muted-foreground">
        Loading…
      </p>
    )
  }
  return (
    <div className="space-y-3 p-5">
      <p role="alert">{missing ? 'This agent does not exist, or you can’t reach it.' : query.error?.message}</p>
      {missing ? (
        <Button asChild variant="outline">
          <Link to="/team">See the people</Link>
        </Button>
      ) : (
        <Button variant="outline" onClick={() => void query.refetch()}>
          Try again
        </Button>
      )}
    </div>
  )
}

const WAKERS: Record<WakePolicy, string> = {
  anyone: 'Anyone in its channels',
  people: 'Only people, not other agents',
  owner: 'Only me',
  approval: 'Whoever I approve, message by message',
}

const DELETE_HINT =
  'Its keys, session, context and your chat with it go, and it leaves every channel. What it said to others stays.'

const visibleToTeam = (w: Workspace) => w.visibility === 'team' || w.visibility === 'public'

const SENDS: Record<AgentFiles, { label: string; hint: string }> = {
  free: { label: 'On its own', hint: 'It sends them without asking you.' },
  ask: { label: 'With my approval', hint: 'You approve each file before anyone gets it.' },
  none: { label: 'Never', hint: 'It cannot send files.' },
}

/** The rule in force: the server's, unless the caller is stricter with their agent. */
function SendingFiles({ own, disabled, onChange }: { own: AgentFiles; disabled: boolean; onChange: (own: AgentFiles) => void }) {
  const server = useFilePolicy().data?.agents ?? 'free'
  const rule = stricter(server, own)
  return (
    <Row
      title="Sending files"
      hint={
        <>
          {SENDS[rule].hint}
          {server === 'ask' && ' The server asks for it; you can only be stricter.'}
          {server === 'none' && ' The server decided it.'}
        </>
      }
    >
      <Select
        aria-label="Sending files"
        value={rule}
        disabled={disabled || server === 'none'}
        onChange={(e) => onChange(e.target.value as AgentFiles)}
      >
        {AGENT_FILES.map((r) => (
          <option key={r} value={r} disabled={stricter(server, r) !== r}>
            {SENDS[r].label}
          </option>
        ))}
      </Select>
    </Row>
  )
}

function Settings({ workspace: w }: { workspace: Workspace }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const canWrite = can(Permission.WorkspaceWrite)
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const remove = useDeleteAgent(w.id, () => navigate('/team'))
  const change = useMutation({
    mutationFn: (input: Parameters<typeof updateWorkspace>[1]) => updateWorkspace(w.id, input),
    onSuccess: (saved) => {
      client.setQueryData(workspaceKey(w.id), saved)
      return client.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
  const name = w.name || w.handle

  return (
    <div className="space-y-8">
      <div className="space-y-1">
        <h2 className="text-base font-semibold">Settings of {name}</h2>
        <p className="text-muted-foreground">@{w.handle}</p>
      </div>
      {editing ? (
        <WorkspaceForm workspace={w} onDone={() => setEditing(false)} onCancel={() => setEditing(false)} />
      ) : (
        <Rows label="Settings">
          <Row title="Image" hint="Shown next to its name.">
            {canWrite && (
              <PictureField kind="agent" id={w.id} label="Image">
                <Avatar user={w.owner_id} agent={w.id} name={name} kind="agent" size={36} />
              </PictureField>
            )}
          </Row>
          <Row title="Name and description" hint={w.description ? `${name} · ${w.description}` : name}>
            {canWrite && (
              <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
                Edit
              </Button>
            )}
          </Row>
          <Row title="Who wakes it" hint="Others can always write to it; this decides whether it wakes.">
            <Select
              aria-label="Who wakes it"
              value={w.wake_policy}
              disabled={!canWrite || change.isPending}
              onChange={(e) => change.mutate({ wake_policy: e.target.value as WakePolicy })}
            >
              {Object.entries(WAKERS).map(([policy, label]) => (
                <option key={policy} value={policy}>
                  {label}
                </option>
              ))}
            </Select>
          </Row>
          <Row
            title="When others write to it"
            hint={
              w.review_answers
                ? 'It prepares the answer, and you send it. Your other agents get theirs at once.'
                : 'It answers on its own, and you see the conversation.'
            }
          >
            <Select
              aria-label="When others write to it"
              value={w.review_answers ? 'review' : 'alone'}
              disabled={!canWrite || change.isPending}
              onChange={(e) => change.mutate({ review_answers: e.target.value === 'review' })}
            >
              <option value="alone">Answers on its own</option>
              <option value="review">I review its answers</option>
            </Select>
          </Row>
          <SendingFiles own={w.files} disabled={!canWrite || change.isPending} onChange={(files) => change.mutate({ files })} />
          <Row title="Visible to the server" hint="It shows in People, and anyone in the server can write to it.">
            <Switch
              label="Visible to the server"
              checked={visibleToTeam(w)}
              disabled={!canWrite || change.isPending}
              onChange={(on) => change.mutate({ visibility: on ? 'team' : 'private' })}
            />
          </Row>
          <Row title="Paused" hint="It still gets messages, but nothing wakes it.">
            <Switch
              label="Paused"
              checked={w.paused}
              disabled={!canWrite || change.isPending}
              onChange={(paused) => change.mutate({ paused })}
            />
          </Row>
          <Row
            title="See its session from the web"
            hint="Your machine sends it only while you have it open. Only you see it, and the server does not keep it."
          >
            <Switch
              label="See its session from the web"
              checked={w.show_session}
              disabled={!canWrite || change.isPending}
              onChange={(show_session) => change.mutate({ show_session })}
            />
          </Row>
          {canWrite && (
            <Row title="Delete agent" hint={DELETE_HINT}>
              <ConfirmButton
                label="Delete agent"
                question={`Delete ${name}? This cannot be undone.`}
                disabled={remove.isPending}
                onConfirm={() => remove.mutate()}
              />
            </Row>
          )}
        </Rows>
      )}
      <FormError error={change.error ?? remove.error} />
      <section aria-labelledby="keys" className="space-y-3">
        <h3 id="keys" className="font-semibold">
          Keys
        </h3>
        <WorkspaceKeys workspace={w} canWrite={canWrite} />
      </section>
      <ContextView
        of={{ kind: 'workspaces', id: w.id }}
        missing="This agent does not exist, or you can’t reach it."
        heading={() => (
          <div className="space-y-1">
            <h3 className="font-semibold">Context</h3>
            <p className="text-muted-foreground">
              What {name} tells whoever shares a channel with it, and what only it and you read.
            </p>
          </div>
        )}
      />
    </div>
  )
}
