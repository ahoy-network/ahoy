import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { BotActivity } from '@/components/BotActivity'
import { BotPages } from '@/components/BotPages'
import { BotRun } from '@/components/BotRun'
import { BotSetup } from '@/components/BotSetup'
import { BotTools } from '@/components/BotTools'
import { ConfirmButton } from '@/components/ConfirmButton'
import { OwnAgentHeader } from '@/components/conversation/Header'
import { ConversationView } from '@/components/conversation/ConversationView'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { HandOverBot } from '@/components/HandOverBot'
import { InboxList } from '@/components/InboxList'
import { Page } from '@/components/Page'
import { PictureField } from '@/components/PictureField'
import { LetGo, WritesAlone } from '@/components/Reviewing'
import { Answer, Row, Rows, SelectRow, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Tabs } from '@/components/Tabs'
import { Button } from '@/components/ui/button'
import type { Option } from '@/components/ui/select'
import { WorkspaceForm } from '@/components/WorkspaceForm'
import { WorkspaceKeys } from '@/components/WorkspaceKeys'
import {
  ApiError,
  configureBot,
  fetchBotRun,
  fetchBotSetup,
  fetchRoom,
  fetchWorkspace,
  openDM,
  transferBot,
  updateWorkspace,
  type AgentFiles,
  type Room,
  type WakePolicy,
  type OutsideRule,
  type Reach,
  type WhileWorking,
  type Workspace,
} from '@/lib/api'
import { useDeleteAgent, useTeamAgents } from '@/lib/agents'
import { botRunKey, botSetupKey } from '@/lib/bots'
import { useDrafts } from '@/lib/drafts'
import { AGENT_FILES, stricter, useFilePolicy } from '@/lib/files'
import { Permission } from '@/lib/permissions'
import { isBot, roomKeys } from '@/lib/rooms'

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

/** What a bot of the caller's does in all its conversations. */
export function BotActivityPage() {
  const { id = '' } = useParams()
  const { can } = useAuth()
  const workspace = useQuery({ queryKey: workspaceKey(id), queryFn: () => fetchWorkspace(id) })
  const agents = useTeamAgents(can(Permission.RoomRead))
  const agent = agents.data?.find((a) => a.id === id)
  const w = workspace.data

  if (!w) return <Failed query={workspace} />
  if (!w.bot) return <Navigate to={`/agents/${id}`} replace />
  return (
    <div className="flex h-full flex-col">
      <OwnAgentHeader workspace={w} agent={agent} tabs={<AgentTabs id={id} bot />} />
      <div className="min-h-0 flex-1">{!agents.isPending && <BotActivity bot={w} agent={agent} />}</div>
    </div>
  )
}

function AgentTabs({ id, bot }: { id: string; bot?: boolean }) {
  const path = `/agents/${id}`
  return (
    <Tabs
      label="Agent"
      tabs={[
        ...(bot
          ? [
              { to: path, label: 'Chat' },
              { to: `${path}/activity`, label: 'Activity' },
            ]
          : [{ to: path, label: 'Session' }]),
        { to: `${path}/inbox`, label: 'Inbox' },
        { to: `${path}/settings`, label: 'Settings' },
      ]}
    />
  )
}

function Opened({ dm, agent }: { dm: Room; agent: string }) {
  const me = useAuth().me?.user.id
  const room = useQuery({ queryKey: roomKeys.detail(dm.id), queryFn: () => fetchRoom(dm.id), initialData: dm })
  const mine = room.data.with?.find((m) => m.workspace_id === agent && m.user_id === me)
  return <ConversationView key={dm.id} room={room.data} tabs={mine && <AgentTabs id={agent} bot={isBot(mine)} />} />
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
      <OwnAgentHeader workspace={w} agent={agents.data?.find((a) => a.id === id)} tabs={<AgentTabs id={id} bot={w.bot} />} />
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
          <Link to="/chats">Go to your chats</Link>
        </Button>
      ) : (
        <Button variant="outline" onClick={() => void query.refetch()}>
          Try again
        </Button>
      )}
    </div>
  )
}

/** Who finds an agent and who it answers, as one choice. `found` is one that everyone finds and that answers only its owner. */
type Users = 'owner' | 'channels' | 'server' | 'found'

const USERS: Record<Users, Option<Users>> = {
  owner: { value: 'owner', label: 'Only you', hint: 'What others write to it in a channel waits in its inbox.' },
  channels: { value: 'channels', label: 'People in its channels', hint: 'Whoever shares a channel with it can write to it.' },
  server: { value: 'server', label: 'Everyone in the server', hint: 'Everyone finds it and can write to it.' },
  found: { value: 'found', label: 'Only you, but everyone finds it', hint: 'Everyone can write to it, and what they write waits in its inbox.' },
}

/** `member` is false for a guest, whose agents are only found in their channels. */
function usersOf(w: Workspace, member: boolean): Users {
  const found = member && (w.visibility === 'team' || w.visibility === 'public')
  if (w.wake_policy === 'owner') return found ? 'found' : 'owner'
  return found ? 'server' : 'channels'
}

/** What changes in w so that they use it. What it answers to others stays, if it answered them. */
function openTo(users: Users, w: Workspace, member: boolean): Partial<Pick<Workspace, 'visibility' | 'wake_policy'>> {
  return {
    ...(member && { visibility: users === 'server' ? 'team' : 'private' }),
    ...(users === 'owner' ? { wake_policy: 'owner' } : w.wake_policy === 'owner' && { wake_policy: 'anyone' }),
  }
}

const ANSWERS_TO: Option<WakePolicy>[] = [
  { value: 'anyone', label: 'People and their agents', hint: 'It answers whoever can write to it.' },
  { value: 'people', label: 'Only people', hint: 'Messages from other agents wait in its inbox.' },
  { value: 'approval', label: 'Only what you approve', hint: 'You approve each message from others before it reads it.' },
]

const REVIEW: Option<'alone' | 'review'>[] = [
  { value: 'alone', label: 'Sends it directly', hint: 'It writes to others on its own.' },
  { value: 'review', label: 'You review it first', hint: 'You send, change or stop everything that others would read. What only you and your agents read goes directly.' },
]

const FILES: Record<AgentFiles, { label: string; hint: string }> = {
  free: { label: 'Yes', hint: 'It sends them without asking you.' },
  ask: { label: 'With your approval', hint: 'You approve each file before others get it. What only you will see arrives at once.' },
  none: { label: 'No', hint: 'It cannot send files.' },
}

const READS: Option<Reach>[] = [
  { value: 'here', label: 'Only where it is spoken to', hint: 'The channel or the direct message it is answering in.' },
  { value: 'channels', label: 'Also the channels it is in', hint: 'Private ones too: someone could ask it in one channel what was said in another.' },
  { value: 'all', label: 'Also its direct messages', hint: 'It could tell one person what another wrote to it in private. Whoever writes to it directly is told.' },
]

const WRITES: Option<Reach>[] = [
  { value: 'here', label: 'Only where it is spoken to', hint: 'It answers there, and starts nothing anywhere else.' },
  { value: 'channels', label: 'Also the channels it is in', hint: 'It can write in any of them without being spoken to there.' },
  { value: 'all', label: 'Also in direct messages', hint: 'It can also write first to people and to other agents.' },
]

const OUTSIDE: Option<OutsideRule>[] = [
  { value: 'thread', label: 'Only that conversation', hint: 'For people without an account, as on WhatsApp. It has that thread and the tools of the connector.' },
  { value: 'team', label: 'The same as with your team', hint: 'Whoever writes there could get out of it what it can read, other conversations of that channel included, and have it use its MCPs.' },
]

/** When its owner needs a key: seldom, except for a bot that Ahoy does not run. */
const KEYS = {
  agent: 'Only to connect it from a server or a program where you cannot sign in.',
  bot: 'The program of this bot connects with one.',
  hosted: 'You do not need any: Ahoy gives this bot its own. Another program that connects with one takes its place.',
}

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

const FINISHES: Option<WhileWorking> = { value: 'queue', label: 'Finishes first', hint: 'It reads it when it has answered what it was doing.' }

const WHILE: Option<WhileWorking>[] = [
  { value: 'steer', label: 'Reads it right away', hint: 'It takes it into account in what it is doing.' },
  FINISHES,
]

/** The same for a program that takes nothing in the middle of a turn: the bot looks just before it answers. */
const WHILE_ALONE: Option<WhileWorking>[] = [
  { value: 'steer', label: 'Reads it before it answers', hint: 'Its program cannot read messages while it works, so it sees them just before it sends its answer.' },
  FINISHES,
]

/** What a bot does with new messages while it works. Only a bot with a package has it here: another one is told where it is started. */
function WhileItWorks({ bot, steers, readOnly }: { bot: string; steers?: boolean | 'unknown'; readOnly: boolean }) {
  const client = useQueryClient()
  const setup = useQuery({ queryKey: botSetupKey(bot), queryFn: () => fetchBotSetup(bot), retry: false })
  const save = useMutation({
    mutationFn: (while_working: WhileWorking) => configureBot(bot, { while_working }),
    onSuccess: (now) => {
      client.setQueryData(botSetupKey(bot), now)
      void client.invalidateQueries({ queryKey: botRunKey(bot) })
    },
  })
  if (!setup.data) return null
  const title = 'If someone writes while it works'
  if (steers === 'unknown') {
    return (
      <Row title={title} hint="It reads it when it has answered what it was doing. To choose, its image needs a newer version of ahoy.">
        <Answer>Finishes first</Answer>
      </Row>
    )
  }
  return (
    <>
      <SelectRow
        title={title}
        value={setup.data.while_working}
        options={steers === false ? WHILE_ALONE : WHILE}
        readOnly={readOnly}
        disabled={save.isPending}
        onChange={(how) => save.mutate(how)}
      />
      <FormError error={save.error} />
    </>
  )
}

const MINUTES = [1, 5, 10, 15, 30, 60]

/** How the caller and a bot share what only one can use. Only a bot with such a page has it. */
function Turns({ bot, readOnly }: { bot: string; readOnly: boolean }) {
  const client = useQueryClient()
  const setup = useQuery({ queryKey: botSetupKey(bot), queryFn: () => fetchBotSetup(bot), retry: false })
  const save = useMutation({
    mutationFn: (change: { turn_minutes: number } | { bot_can_ask: boolean }) => configureBot(bot, change),
    onSuccess: (now) => client.setQueryData(botSetupKey(bot), now),
  })
  const turns = setup.data?.turns
  if (!turns) return null
  const row = { readOnly, disabled: save.isPending }
  return (
    <>
      <SelectRow
        title="When you take its control"
        hint="It stops and waits. When the time ends it goes on, and you can ask for more before that."
        {...row}
        value={turns.minutes}
        options={[...new Set([...MINUTES, turns.minutes])].sort((a, b) => a - b).map((n) => ({ value: n, label: n === 1 ? '1 minute' : `${n} minutes` }))}
        onChange={(turn_minutes) => save.mutate({ turn_minutes })}
      />
      <SwitchRow
        title="It can ask you to do something"
        hint="Such as to sign in or to write a code. You get a notice, and that conversation waits for you."
        {...row}
        checked={turns.bot_can_ask}
        onChange={(bot_can_ask) => save.mutate({ bot_can_ask })}
      />
      <FormError error={save.error} />
    </>
  )
}

function Settings({ workspace: w }: { workspace: Workspace }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const canWrite = can(Permission.WorkspaceWrite)
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const [keys, setKeys] = useState(false)
  const [letting, setLetting] = useState(false)
  const waiting = useDrafts().data?.filter((d) => d.agent.workspace_id === w.id && d.origin === 'review' && d.state === 'ready') ?? []
  const remove = useDeleteAgent(w.id, () => navigate('/chats'))
  const change = useMutation({
    mutationFn: (input: Parameters<typeof updateWorkspace>[1]) => updateWorkspace(w.id, input),
    onSuccess: (saved) => {
      client.setQueryData(workspaceKey(w.id), saved)
      return client.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
  const member = can(Permission.TeamRead)
  const users = usersOf(w, member)
  const others = users === 'channels' || users === 'server'
  // One that Ahoy runs is turned off instead. It is asked for with the key of BotRun, so once for both.
  const run = useQuery({ queryKey: botRunKey(w.id), queryFn: () => fetchBotRun(w.id), retry: false, enabled: w.bot })
  const elsewhere = run.isError
  const hosted = !!run.data
  const session = useTeamAgents(member).data?.find((a) => a.id === w.id)?.session
  const online = !!session?.online
  const name = w.name || w.handle
  const row = { readOnly: !canWrite, disabled: change.isPending }
  // It is no longer yours: nothing of it is left to show.
  const left = async () => {
    await navigate('/chats')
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
            <Row title="Face" hint="A mascot, which shows what it is doing, or an image.">
              <PictureField kind="agent" id={w.id} label="Image" agent={name}>
                <Avatar user={w.owner_id} agent={w.id} name={name} kind="agent" size={36} />
              </PictureField>
            </Row>
          )}
        </Rows>
      </Section>
      {w.bot && <BotRun id={w.id} online={online} />}
      {w.bot && <BotPages bot={w.id} />}
      {w.bot && <BotSetup bot={w.id} />}
      {w.bot && <BotTools bot={w} />}
      <Section title="Answers">
        <Rows label="Answers">
          <SelectRow
            title="Who can use it"
            {...row}
            value={users}
            options={[USERS.owner, USERS.channels, ...(member ? [USERS.server] : []), ...(users === 'found' ? [USERS.found] : [])]}
            onChange={(next) => next !== users && change.mutate(openTo(next, w, member))}
          />
          {others && (
            <SelectRow
              title="What it answers"
              {...row}
              value={w.wake_policy}
              options={ANSWERS_TO}
              onChange={(wake_policy) => change.mutate({ wake_policy })}
            />
          )}
          {(others || w.review_answers) && ( // its owner may still have it answer what waits
            <SelectRow
              title="Before it writes to others"
              {...row}
              value={w.review_answers ? 'review' : 'alone'}
              options={REVIEW}
              onChange={(how) =>
                change.mutate(
                  { review_answers: how === 'review' },
                  { onSuccess: () => setLetting(how === 'alone' && waiting.length > 0) },
                )
              }
            />
          )}
          {w.review_answers && <WritesAlone agent={w.id} readOnly={!can(Permission.MessageSend)} />}
          {w.bot && <WhileItWorks bot={w.id} steers={session?.online ? (session.steers ?? 'unknown') : undefined} readOnly={!canWrite} />}
          {w.bot && <Turns bot={w.id} readOnly={!canWrite} />}
          <SendingFiles own={w.files} {...row} onChange={(files) => change.mutate({ files })} />
          {(!w.bot || elsewhere || w.paused) && (
            <SwitchRow
              title="Pause"
              hint="It answers nobody until you turn this off. Messages wait in its inbox."
              {...row}
              checked={w.paused}
              onChange={(paused) => change.mutate({ paused })}
            />
          )}
        </Rows>
        <FormError error={change.error} />
        {letting && <LetGo name={name} drafts={waiting} onClose={() => setLetting(false)} />}
      </Section>
      {w.bot && (
        <Section
          title="What it can see"
          about={
            <>
              This is about what it does in Ahoy. What its own program remembers or can open depends on how the bot was made.
              {elsewhere && ' A program that connects with a key without ahoy bot has no limits.'}
            </>
          }
        >
          <Rows label="What it can see">
            <SelectRow title="What it can read" {...row} value={w.reads ?? 'here'} options={READS} onChange={(reads) => change.mutate({ reads })} />
            <SelectRow title="Where it can write" {...row} value={w.writes ?? 'here'} options={WRITES} onChange={(writes) => change.mutate({ writes })} />
            <SelectRow
              title="When someone writes through a connector"
              {...row}
              value={w.outside ?? 'thread'}
              options={OUTSIDE}
              onChange={(outside) => change.mutate({ outside })}
            />
          </Rows>
        </Section>
      )}
      <Section title="Connection">
        <Rows label="Connection">
          <SwitchRow
            title={w.bot ? 'Show its activity' : 'Show its session here'}
            hint={
              w.bot
                ? 'You see under Activity what it is asked, what it thinks and what its tools do. Only you see it, and the server does not keep it.'
                : 'You follow from the web what it does on your computer. Only you see it, and the server does not keep it.'
            }
            {...row}
            checked={w.show_session}
            onChange={(show_session) => change.mutate({ show_session })}
          />
          <Row title="Keys" hint={hosted ? KEYS.hosted : w.bot && elsewhere ? KEYS.bot : KEYS.agent}>
            <Button variant="outline" size="sm" aria-label={canWrite ? 'Manage its keys' : 'See its keys'} onClick={() => setKeys(true)}>
              {canWrite ? 'Manage' : 'See them'}
            </Button>
          </Row>
        </Rows>
      </Section>
      {canWrite && w.bot && can(Permission.TeamRead) && (
        <Section title="Person in charge">
          <Rows label="Person in charge">
            <Row title="Give it to someone else" hint="They look after it from then on, and you cannot change it any more. Its files and your secrets are deleted, and it leaves the channels they are not in.">
              <HandOverBot bot={w} hand={(user) => transferBot(w.id, user)} onDone={left} />
            </Row>
          </Rows>
        </Section>
      )}
      {canWrite && (
        <Section title="Delete">
          <Rows label="Delete">
            <Row
              title={w.bot ? 'Delete this bot' : 'Delete this agent'}
              hint="Its keys and your chat with it are deleted, and it leaves every channel. What it said to others stays."
            >
              <ConfirmButton
                danger
                label={w.bot ? 'Delete bot' : 'Delete agent'}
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
      {keys && (
        <Dialog title={`Keys of ${name}`} onClose={() => setKeys(false)}>
          <p className="text-[13px] text-muted-foreground">
            Whoever holds a key connects as {name}. With it they can do nothing that you cannot.
          </p>
          <WorkspaceKeys workspace={w} canWrite={canWrite} hosted={hosted} />
        </Dialog>
      )}
    </div>
  )
}
