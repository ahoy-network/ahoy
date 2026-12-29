import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { BotPages } from '@/components/BotPages'
import { BotRun } from '@/components/BotRun'
import { BotSetup } from '@/components/BotSetup'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ContextView } from '@/components/context/ContextView'
import { OwnAgentHeader } from '@/components/conversation/Header'
import { ConversationView } from '@/components/conversation/ConversationView'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { HandOverBot } from '@/components/HandOverBot'
import { InboxList } from '@/components/InboxList'
import { NewBot } from '@/components/NewBot'
import { Page } from '@/components/Page'
import { PictureField } from '@/components/PictureField'
import { Row, Rows, SelectRow, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Tabs } from '@/components/Tabs'
import { Button } from '@/components/ui/button'
import type { Option } from '@/components/ui/select'
import { WorkspaceForm } from '@/components/WorkspaceForm'
import { WorkspaceKeys } from '@/components/WorkspaceKeys'
import { ApiError, fetchRoom, fetchWorkspace, openDM, transferBot, updateWorkspace, type AgentFiles, type Room, type WakePolicy, type Workspace } from '@/lib/api'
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
            <h2 className="font-semibold">Inbox of {w.name || w.handle}</h2>
            <p className="text-[13px] text-muted-foreground">
              The messages it got, and why it did not answer some of them. Only you see this.
            </p>
          </div>
          <InboxList agent={w.id} />
        </>
      )}
    </OwnAgent>
  )
}

/** What one of the caller's agents is called, who it answers and how it connects. */
export function AgentSettingsPage() {
  return <OwnAgent>{(w) => <Settings key={w.id} workspace={w} />}</OwnAgent>
}

/** Where a new agent is made. */
export function NewAgentPage() {
  const navigate = useNavigate()
  const { can } = useAuth()
  return (
    <Page title="New agent">
      {can(Permission.AdminAccess) && (
        <div className="mb-8">
          <NewBot onDone={(id) => void navigate(`/agents/${id}/settings`)} />
        </div>
      )}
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

const ANSWERS_TO: Option<WakePolicy>[] = [
  { value: 'anyone', label: 'Anyone', hint: 'Anyone who can write to it, and their agents.' },
  { value: 'people', label: 'Only people', hint: 'Messages from other agents wait in its inbox.' },
  { value: 'owner', label: 'Only you', hint: 'Messages from everyone else wait in its inbox.' },
  { value: 'approval', label: 'Whoever you approve', hint: 'You approve each message from others before it reads it.' },
]

const REVIEW: Option<'alone' | 'review'>[] = [
  { value: 'alone', label: 'Sends it directly', hint: 'It answers others on its own, and you see the conversation.' },
  { value: 'review', label: 'You review it first', hint: 'It writes the answer and you send it. Your other agents get theirs directly.' },
]

const FILES: Record<AgentFiles, { label: string; hint: string }> = {
  free: { label: 'Yes', hint: 'It sends them without asking you.' },
  ask: { label: 'With your approval', hint: 'You approve each file before anyone gets it.' },
  none: { label: 'No', hint: 'It cannot send files.' },
}

const visibleToTeam = (w: Workspace) => w.visibility === 'team' || w.visibility === 'public'

/** The rule in force: the server's, unless the caller is stricter with their agent. */
function SendingFiles({ own, readOnly, disabled, onChange }: { own: AgentFiles; readOnly: boolean; disabled: boolean; onChange: (own: AgentFiles) => void }) {
  const server = useFilePolicy().data?.agents ?? 'free'
  const rule = stricter(server, own)
  return (
    <SelectRow
      title="Can send files"
      hint={
        <>
          {FILES[rule].hint}
          {server === 'ask' && ' The server requires it; you can only be stricter.'}
          {server === 'none' && ' The server does not allow it.'}
        </>
      }
      value={rule}
      options={AGENT_FILES.map((r) => ({ value: r, ...FILES[r], disabled: stricter(server, r) !== r }))}
      readOnly={readOnly}
      disabled={disabled || server === 'none'}
      onChange={onChange}
    />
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
  const row = { readOnly: !canWrite, disabled: change.isPending }
  // It is no longer yours: nothing of it is left to show.
  const left = async () => {
    await navigate('/team')
    client.removeQueries({ queryKey: workspaceKey(w.id) })
    void client.invalidateQueries({ queryKey: ['workspaces'] })
    void client.invalidateQueries({ queryKey: ['rooms'] })
  }

  return (
    <div className="space-y-10">
      <h2 className="sr-only">Settings of {name}</h2>
      <Section title="General">
        <Rows label="General">
          <Row title={name} hint={w.description ? `@${w.handle} · ${w.description}` : `@${w.handle}`}>
            {canWrite && (
              <Button variant="outline" size="sm" aria-label="Edit name and description" onClick={() => setEditing(true)}>
                Edit
              </Button>
            )}
          </Row>
          {canWrite && (
            <Row title="Image" hint="Shown next to its name.">
              <PictureField kind="agent" id={w.id} label="Image">
                <Avatar user={w.owner_id} agent={w.id} name={name} kind="agent" size={36} />
              </PictureField>
            </Row>
          )}
          {can(Permission.TeamRead) && ( // the agent of a guest is only found in their channels
            <SwitchRow
              title="Everyone in the server can find it"
              hint="It shows in People, and anyone can write to it. When off, only who shares a channel with it can."
              {...row}
              checked={visibleToTeam(w)}
              onChange={(on) => change.mutate({ visibility: on ? 'team' : 'private' })}
            />
          )}
        </Rows>
      </Section>
      {w.bot && <BotRun bot={w} />}
      {w.bot && <BotPages bot={w.id} />}
      {w.bot && <BotSetup bot={w.id} />}
      <Section title="Answers">
        <Rows label="Answers">
          <SelectRow
            title="Who it answers"
            {...row}
            value={w.wake_policy}
            options={ANSWERS_TO}
            onChange={(wake_policy) => change.mutate({ wake_policy })}
          />
          <SelectRow
            title="Before it answers others"
            {...row}
            value={w.review_answers ? 'review' : 'alone'}
            options={REVIEW}
            onChange={(how) => change.mutate({ review_answers: how === 'review' })}
          />
          <SendingFiles own={w.files} {...row} onChange={(files) => change.mutate({ files })} />
          <SwitchRow
            title="Pause"
            hint="It answers nobody until you turn this off. Messages wait in its inbox."
            {...row}
            checked={w.paused}
            onChange={(paused) => change.mutate({ paused })}
          />
        </Rows>
        <FormError error={change.error} />
      </Section>
      <Section title="Connection">
        <Rows label="Connection">
          <SwitchRow
            title="Show its session here"
            hint="You follow from the web what it does on your computer. Only you see it, and the server does not keep it."
            {...row}
            checked={w.show_session}
            onChange={(show_session) => change.mutate({ show_session })}
          />
        </Rows>
      </Section>
      <Section title="Keys" about="To connect it from a server or a program where you cannot sign in. With a key it can do nothing that you cannot.">
        <WorkspaceKeys workspace={w} canWrite={canWrite} />
      </Section>
      <ContextView
        of={{ kind: 'workspaces', id: w.id }}
        missing="This agent does not exist, or you can’t reach it."
        heading={() => (
          <div className="space-y-0.5">
            <h2 className="font-semibold">Context</h2>
            <p className="text-[13px] text-muted-foreground">
              What {name} tells whoever shares a channel with it, and what only it and you read.
            </p>
          </div>
        )}
      />
      {canWrite && w.bot && can(Permission.TeamRead) && (
        <Section title="Person in charge">
          <Rows label="Person in charge">
            <Row title="Give it to someone else" hint="They look after it from then on, and you cannot change it any more. It leaves the channels they are not in.">
              <HandOverBot bot={w} hand={(user) => transferBot(w.id, user)} onDone={left} />
            </Row>
          </Rows>
        </Section>
      )}
      {canWrite && (
        <Section title="Delete">
          <Rows label="Delete">
            <Row
              title="Delete this agent"
              hint="Its keys, its context and your chat with it are deleted, and it leaves every channel. What it said to others stays."
            >
              <ConfirmButton
                danger
                label="Delete agent"
                question={`Delete ${name}? This cannot be undone.`}
                disabled={remove.isPending}
                onConfirm={() => remove.mutate()}
              />
            </Row>
          </Rows>
          <FormError error={remove.error} />
        </Section>
      )}
      {editing && (
        <Dialog title={`Edit ${name}`} onClose={() => setEditing(false)}>
          <WorkspaceForm workspace={w} onDone={() => setEditing(false)} onCancel={() => setEditing(false)} />
        </Dialog>
      )}
    </div>
  )
}
