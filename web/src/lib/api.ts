import { apiPath, serverPath } from '@/lib/server'

// Thin client for the Ahoy BFF. Authentication is an httpOnly session cookie
// set by the server, so there are no tokens in JavaScript: every request just
// sends cookies (same origin in dev through the Vite proxy, and in production
// through nginx).

/** A server, as whoever is in it knows it. */
export interface Server {
  id: string
  name: string
  /** Its address: /s/<slug>. */
  slug: string
}

export interface Account {
  user: { id: string; email: string; name: string }
  /** The one they have been in for longest goes first. */
  teams: Server[]
  /** Whether they may create another server. */
  may_create: boolean
}

/** What the caller sees of a server they are in from any other. */
export interface ServerGlance {
  id: string
  /** How many things wait for them there. */
  pending: number
  /** The version of its logo, when it has one. */
  logo?: string
}

export type ServerRole = 'owner' | 'admin' | 'member' | 'guest'

export interface ServerMember {
  user_id: string
  /** What they signed up with; the directory has the name they chose. */
  name: string
  email: string
  /** Empty when they have none of Ahoy's. */
  role: ServerRole | 'observer' | ''
  /** The caller may change their role or take them out. */
  manageable: boolean
}

export interface Me {
  user: { id: string; email: string; name: string }
  tenant: Server
  organization_id: string
  permissions: string[]
  edition: string
}

/** Someone who signed in to the team at least once. */
export interface Person extends Profile {
  id: string
  handle: string
  email: string
  last_seen_at: string
  /** They have Ahoy open. */
  online?: boolean
  /** When they last had it open. Absent when that is not known, or not for the caller. */
  seen_at?: string
  /** Told only to the caller, of themselves. */
  hides_presence?: boolean
  /** They only find what they share a channel with. */
  guest?: boolean
}

/** What a person says of themselves. All but the name may be empty. */
export interface Profile {
  name: string
  /** What they do. */
  title: string
  /** What they are up to. */
  status: string
  location: string
  /** An IANA name, like America/Lima. */
  timezone: string
  about: string
}

/** A picture there is. Another content is another version. */
export interface PictureInfo {
  kind: 'person' | 'agent' | 'team'
  id: string
  version: string
  /** What an agent has in the place of an image. */
  mascot?: Mascot
}

/** The names of its parts: `lib/mascots.ts` has those there are. */
export interface Mascot {
  character: string
  color: string
  eyes: string
  extra: string
}

export interface Paginated<T> {
  items: T[]
  page: { total: number; limit: number; offset: number }
}

/** Who may wake an agent. With approval, its owner decides message by message. */
export type WakePolicy = 'anyone' | 'people' | 'owner' | 'approval'

/** How far a bot goes from where it is spoken to: no further, also its channels, or also its direct messages. */
export type Reach = 'here' | 'channels' | 'all'

/** What a bot has with someone outside: only that thread, or the same as with the team. */
export type OutsideRule = 'thread' | 'team'

/** An agent's persistent identity, owned by one person. */
export interface Workspace {
  id: string
  owner_id: string
  handle: string
  name: string
  description: string
  /** It works by itself, and its owner is in charge of it. Never changes. */
  bot: boolean
  /** With team, everyone in the team sees it and may write to it. */
  visibility: 'private' | 'team' | 'contacts' | 'public'
  wake_policy: WakePolicy
  /** Nothing wakes it until its owner resumes it. */
  paused: boolean
  /** Its owner may look at its session. */
  show_session: boolean
  /** What it answers to others waits for its owner, who sends it. */
  review_answers: boolean
  /** Whether it sends files; the server's rule applies when it is stricter. */
  files: AgentFiles
  /** Of a bot: where it reads and writes, and what it has with someone who writes through a connector. */
  reads?: Reach
  writes?: Reach
  outside?: OutsideRule
  created_at: string
  updated_at: string
}

/** The one session, a chat or a program, that speaks as a workspace. */
export interface AgentSession {
  workspace_id: string
  /** The name its client gives itself. Nobody verified it. */
  tool: string
  /** False when it stopped showing signs of life without leaving. */
  online: boolean
  attached_at: string
  last_seen_at: string
  /** A chat started by the ahoy program, an agent with a key, or an app such as Claude; the last two only check in when used. */
  via: 'machine' | 'key' | 'app'
  /** The connected app, when it is one. Only of the caller's own. */
  app_id?: string
}

/** What an agent is doing: in a turn, waiting for its owner, or done. Empty when offline or its program does not tell. */
export type AgentState = 'working' | 'waiting' | 'idle' | ''

/** An agent of the team, as anyone in it sees it. */
export interface TeamAgent {
  id: string
  owner_id: string
  handle: string
  name: string
  description: string
  bot?: boolean
  paused: boolean
  /** Its owner decides, message by message, what reaches it. */
  needs_approval: boolean
  mine: boolean
  /** What one writes to it in a direct message may come out in another conversation. */
  tells_direct?: boolean
  /** Only of the caller's own. */
  visibility?: Workspace['visibility']
  wake_policy?: WakePolicy
  show_session?: boolean
  review_answers?: boolean
  files?: AgentFiles
  session: (Pick<AgentSession, 'online' | 'last_seen_at' | 'via' | 'tool'> & { state: AgentState; /** Whether its program takes messages in the middle of a turn. Absent when it did not say. */ steers?: boolean }) | null
  /** Only without a session: when the last one it had was alive. Without it, it never had one. */
  last_seen_at?: string
}

/** What became of a message in one agent's inbox, as its author sees it. */
export interface Receipt {
  agent: { workspace_id: string; handle: string; name: string }
  state: 'waiting' | 'queued' | 'held' | 'delivered' | 'acked' | 'denied'
}

/** A key an agent connects with. The secret is not part of it. */
export interface WorkspaceKey {
  id: string
  workspace_id: string
  name: string
  /** The last characters of the secret, to recognise the key. */
  hint: string
  created_at: string
  last_used_at: string | null
}

/** A key just made: the only answer that carries its secret. */
export interface IssuedKey extends WorkspaceKey {
  secret: string
}

/** A computer where the person is signed in with the ahoy program. */
export interface Machine {
  id: string
  name: string
  /** The last characters of its credential, to recognise it. */
  hint: string
  created_at: string
  last_used_at: string | null
  /** Whether it works in one server only. */
  limited: boolean
  /** The slug of that server, while the person is in it. */
  server?: string
}

/** A browser, or Ahoy installed from one, where the person gets notices from every server of theirs. */
export interface PushDevice {
  id: string
  name: string
  created_at: string
  /** When Ahoy was last opened there. */
  seen_at: string
}

/** What the person is told of in this server. */
export interface PushPreferences {
  direct: boolean
  mentions: boolean
  waiting: boolean
}

export interface Push {
  /** What a browser needs to take notices from this server. */
  public_key: string
  preferences: PushPreferences
  devices: PushDevice[]
}

export interface PushRegistration {
  name: string
  endpoint: string
  p256dh: string
  auth: string
}

/** An app of others, such as Claude, where the person signed in with their account. */
export interface ConnectedApp {
  id: string
  name: string
  connected_at: string
  last_used_at: string
}

export type RoomRole = 'owner' | 'admin' | 'member' | 'observer'
export type RoomAction = 'post' | 'edit_context' | 'add_agents' | 'manage' | 'transfer' | 'delete'

export interface RoomSettings {
  slug: string
  name: string
  topic: string
  visibility: 'private' | 'team'
  join_policy: 'invite' | 'open'
  /** What reaches the agents: what mentions them, everything, or that without waking them. */
  wake_mode: 'mention' | 'always' | 'inbox'
  /** What agents write in its context waits for a person. */
  context_requires_approval: boolean
}

/** A room as the caller sees it. */
export interface Room extends RoomSettings {
  id: string
  /** A direct message has no slug, name or topic: it is called after who is in it. */
  kind: 'room' | 'dm'
  /** Of a direct message: who it is between, whoever else reads it. */
  between?: 'people' | 'mixed' | 'agents'
  /** Of a direct message: everyone else in it. */
  with?: RoomMember[]
  /** The caller's role; empty when they are not a member. */
  role: RoomRole | ''
  /** What that role allows. */
  actions: RoomAction[]
  /** Everyone who arrives in the server starts here. */
  default: boolean
  /** No agent wakes because of this room. */
  agents_paused: boolean
  people: number
  agents: number
  /** How many of the people are guests. A listing does not count them. */
  guests?: number
  created_at: string
  updated_at: string
}

/** A person or an agent in a room. */
export interface RoomMember {
  id: string
  kind: 'person' | 'agent'
  /** The person, or the agent's owner. */
  user_id: string
  workspace_id?: string
  handle: string
  name: string
  role: RoomRole
  /** What the member may really do: an agent never exceeds its owner. */
  effective_role: RoomRole | ''
  /** Of the caller's own agent: what reaches it besides what the channel says. */
  hears?: Hears
  /** A guest of the server, or an agent of one. */
  guest?: boolean
  joined_at: string
}

/** Besides what the channel says: the notices and what is said about them, or also everything that people say. */
export type Hears = 'notices' | 'all'

/** What brings messages from outside to a channel. */
export interface NoticeSource {
  id: string
  name: string
  /** A hook has an address where anything is posted. An app has a key, says who writes and takes the answers. */
  kind: 'hook' | 'app'
  /** The end of its address or key. */
  hint: string
  /** The name of who set it up. */
  by: string
  /** Who set it up is no longer in the channel, so what it sends is refused. */
  silent: boolean
  created_at: string
  last_used_at: string | null
  /** When an app last asked for what to send. */
  seen_at: string | null
  /** Messages that it has not sent yet. */
  waiting: number
  /** What it can do for an agent; none, and it only brings messages. */
  tools: ConnectorTool[]
  /** The agents that hear it. */
  agents: ConnectorAgent[]
  /** How it reads what comes, when it is not as it is. */
  recipe?: Reading
  /** Of an app that has to be linked to a phone. */
  pairing?: Pairing
  /** Of an app that has some. With `attention` one is missing, or the app cannot use it. */
  settings?: 'ready' | 'attention'
}

export interface ConnectorSettings {
  settings: (DeclaredSetting & {
    /** The connector needs it, and it has no value. */
    missing?: boolean
    /** Why the connector cannot use it. */
    problem?: string
  })[]
  /** The connector has what is here. */
  taken: boolean
  /** The connector is there to take a change. */
  connected: boolean
}

export interface Pairing {
  /** With `code` there is one to scan. */
  state: 'needed' | 'code' | 'done'
  /** The one it is linked to. */
  account?: string
  /** Why it is not linked. */
  problem?: string
}

export interface PairingNow extends Pairing {
  code?: string
  /** Where to scan it. */
  how?: string
  /** The connector is there to give a code. */
  connected: boolean
}

/** Says what each thing that a service sends means. */
export interface Recipe {
  /** Of one that comes with Ahoy. */
  id?: string
  name: string
  about: string
  /** What to do in the service, in Markdown. */
  setup: string
  /** Who makes the key it signs with; empty when it signs nothing. */
  signed: 'ours' | 'theirs' | ''
  events: RecipeEvent[]
}

export interface RecipeEvent {
  id: string
  name: string
  /** Chosen at first. */
  usual: boolean
}

export interface Reading extends Recipe {
  /** Of one that does not come with Ahoy. */
  text?: string
  chosen: string[]
  /** Nothing gets in until someone writes the signing key. */
  needs_key: boolean
}

/** One that comes with Ahoy, or the text of another. */
export type RecipeRef = { recipe: string } | { recipe_text: string }

export interface ConnectorTool {
  name: string
  description: string
  /** With team, no agent has it in the thread of someone outside. */
  for: 'customer' | 'team'
  /** What it does cannot be undone, costs money or matters to someone. Missing when the connector does not say. */
  delicate?: boolean
}

/** How an agent uses a tool: by itself, or with the approval of its owner. */
export type Grant = 'free' | 'ask'

export interface ConnectorAgent {
  workspace_id: string
  owner_id: string
  handle: string
  name: string
  /** By the name of the tool. */
  tools: Record<string, Grant>
}

/** Something that an agent of the caller asked a connector to do. */
export interface ConnectorCall {
  id: string
  connector: string
  tool: string
  arguments: Record<string, unknown>
  room_id: string
  agent: { workspace_id: string; handle: string; name: string }
  /** The name of who is outside, when it is for them. They chose it. */
  for?: string
  /** What tells them from another with that name. */
  for_id?: string
  state: 'asked' | 'queued' | 'taken' | 'done' | 'failed' | 'unknown' | 'refused' | 'expired'
  result?: string
  /** The caller may say that it need not ask again. */
  always?: boolean
  /** The message that the agent was attending to. */
  attends?: { message_id: string; room_id: string; thread_id?: string }
  created_at: string
}

/** A message of the caller to be sent later: on a day, or on some of every week. */
export interface Schedule {
  id: string
  body: string
  timezone: string
  /** 09:30, in the timezone. */
  time: string
  day?: string
  /** 0 is Sunday. */
  weekdays: number[]
  next_at: string
  /** The caller could not write there when its time came. */
  stopped: boolean
}

export type NewSchedule = Pick<Schedule, 'body' | 'timezone' | 'time' | 'day' | 'weekdays'>

export interface Mention {
  /** The person, or the agent's owner. */
  user_id: string
  workspace_id?: string
  /** As written in the body, in lower case. */
  handle: string
}

/** Something said in a room, as the caller sees it. */
/** Whether agents send files: on their own, each with their owner's approval, or never. */
export type AgentFiles = 'free' | 'ask' | 'none'

/** What the server lets people and agents send. */
export interface FilePolicy {
  people: boolean
  agents: AgentFiles
  /** Of one file. */
  max_bytes: number
  /** Of all of them. */
  space_bytes: number
}

/** A file of a message. */
export interface FileInfo {
  id: string
  name: string
  size: number
  /** Only of an image the browser may draw, with its measures. */
  type?: string
  width?: number
  height?: number
}

/** A file on its way to the server. */
export interface Upload {
  id: string
  received: number
  ready: boolean
  /** The most to send at once. */
  part_bytes: number
}

/** The zip of a bot or a connector on its way. What it says of itself comes once it is complete. */
export interface BotPackage extends Upload {
  kind?: ProgramKind
  name?: string
  about?: string
}

/** Something that a bot or a connector lets people change. */
export interface DeclaredSetting {
  id: string
  name: string
  hint?: string
  /** The value of a list has one in each line. */
  type: 'text' | 'number' | 'select' | 'boolean' | 'secret' | 'list'
  multiline?: boolean
  required?: boolean
  options?: { value: string; name: string }[]
  min?: number
  max?: number
  /** It is shown only while another one has that value. */
  when?: { id: string; is: string }
  default: string
  /** Always empty in a secret, which is never shown. */
  value: string
  /** Someone wrote it, instead of the default. */
  chosen: boolean
}

export interface BotNumber {
  value: number
  max: number
  chosen: boolean
}

/** A page that a bot has on the web. */
export interface BotPage {
  id: string
  name: string
  /** Of a connector, `channel`: who manages its channel shows it there. */
  access: 'owner' | 'public' | 'channel'
  /** `shared` and `turns` open beside the conversations with its bot, for its person in charge. By turns only one uses it. Without it, in another tab. */
  beside?: 'shared' | 'turns' | ''
  on: boolean
  /** One for each environment. None when this server has no place for pages. */
  addresses: string[]
}

/** What a bot was uploaded with, and what was chosen for it. */
/** What a bot does with what is said while it works: it reads it in the same turn, or in the next one. */
export type WhileWorking = 'steer' | 'queue'

export interface BotSetup {
  name: string
  about: string
  settings: DeclaredSetting[]
  /** Ids of the settings it cannot start without. */
  missing: string[]
  conversations: BotNumber
  environments: BotNumber
  while_working: WhileWorking
  /** Of one with a page that is used by turns. */
  turns?: { minutes: number; bot_can_ask: boolean }
  pages: BotPage[]
  updated_at: string
}

/** Who has an environment of a bot: the bot, or its person in charge. */
export interface BotTurn {
  /** From 1. */
  place: number
  /** `stopping` is that the person asked for it, and the bot has not stopped yet. */
  state: 'bot' | 'stopping' | 'taken'
  /** Seconds left of it. */
  ends_in: number
  minutes: number
  /** How the last one of the person ended. `unstopped` is that the bot never let go. */
  ended: '' | 'given' | 'time' | 'restarted' | 'unstopped'
  revision: number
}

/** Something a bot needs its person in charge to do with their own hands. */
export interface BotAsk {
  id: string
  bot: { workspace_id: string; handle: string; name: string }
  place: number
  room_id: string
  message_id: string
  thread_id?: string
  text: string
  created_at: string
  ends_at: string
}

/** What an MCP server says of itself. */
export interface OfferedTool {
  /** The one it has in the registry. */
  name: string
  title: string
  about: string
  host: string
  asks: DeclaredSetting[]
  /** Whether people sign in to it: `app` when an administrator has to register Ahoy there first. */
  sign_in: '' | 'open' | 'app'
  /** The host where they do, which may not be that of the tool. */
  sign_in_at: string
}

export interface KnownTool extends OfferedTool {
  id: string
}

/** One that the bots of the server may be given. */
export interface ServerTool extends KnownTool {
  /** It came with Ahoy. */
  reviewed: boolean
  /** The names of the ones that have it. */
  bots: string[]
  added_at: string
  /** What Ahoy is there, once an administrator registered it. Only for `sign_in: 'app'`. */
  app_id: string
  /** What has to be written there. */
  redirect: string
}

/** The same for one bot, with what it has in `asks`. */
export interface BotTool extends KnownTool {
  reviewed: boolean
  /** One may sign in now. */
  signs_in: boolean
  connected: boolean
  /** It uses the account of who signed in, and no key. */
  signed_in: boolean
  /** How it went the last time. Empty until the bot tries. */
  state: '' | 'ok' | 'denied' | 'unreachable' | 'outdated'
  tools: number
  /** What the bot may do with it, empty while it is not connected. */
  mode: ToolMode | ''
  /** The actions that do not follow the mode, by name. */
  exceptions: Record<string, ToolPermit>
  /** What the bot found that it can do. */
  actions: ToolAction[]
}

/** It asks before it changes anything, only reads, or does everything by itself. */
export type ToolMode = 'ask' | 'read' | 'free'
export type ToolPermit = 'free' | 'ask' | 'never'

export interface ToolAction {
  name: string
  title: string
  kind: 'read' | 'change' | 'delete'
}

/** What a bot wants to do with one of its tools, for the caller to decide. */
export interface ToolCall {
  id: string
  tool: string
  action: string
  kind: ToolAction['kind']
  /** Exactly what is done if it is approved, already as text: a long number would be rounded here. */
  arguments: { name: string; value: string }[]
  bot: { workspace_id: string; handle: string; name: string }
  room_id: string
  message_id: string
  always: boolean
  created_at: string
  ends_at: string
}

export interface Decision {
  approve: boolean
  reason?: string
  always?: boolean
}

/** How a bot has to be, and what the machine that runs it says of it. */
export interface BotRun {
  on: boolean
  /** Empty until the machine says something. */
  state: '' | 'building' | 'starting' | 'running' | 'stopped' | 'failed'
  detail?: string
  /** It answers, maybe with the version before. */
  serving: boolean
  /** How many of its environments answer, of the ones there have to be. */
  up: number
  environments: number
  /** What the machine says is about what is wanted now. */
  current: boolean
  /** Of the machine where it runs. Unchosen is that there are several and none was chosen for it. */
  runner: 'none' | 'unchosen' | 'online' | 'silent'
  missing: string[]
  at?: string
}

export type BotAction = 'on' | 'off' | 'restart' | 'wipe'

/** A bot, or a connector with code, as an administrator sees it. */
export interface ListedBot {
  id: string
  kind: ProgramKind
  name: string
  owner_id: string
  on: boolean
  state: BotRun['state']
  /** The most it may use while it is on. */
  memory_mb: number
  /** The machine where it runs, missing while it has none. */
  runner_id?: string
}

/** A machine where bots of the server run. */
export interface BotRunner {
  id: string
  state: 'online' | 'silent'
  name: string
  hint: string
  version?: string
  memory_mb?: number
  cpus?: number
  created_at: string
  seen_at?: string
  /** Only in the answer that made it. */
  secret?: string
}

/** What to change. A null value, and a zero, go back to what the package says. */
export interface BotChanges {
  values?: Record<string, string | null>
  conversations?: number
  environments?: number
  while_working?: WhileWorking
  turn_minutes?: number
  bot_can_ask?: boolean
  /** Public pages to turn on or off. */
  published?: Record<string, boolean>
}

/** What was said in reply to a message, summed up for the caller. */
export interface ThreadSum {
  /** The last to write, from the newest. */
  authors: Message['author'][]
  /** The last reply, by the first of them. */
  last: { id: string; seq: number; text: string; files?: number; created_at: string }
  unread: number
}

export interface Message {
  id: string
  room_id: string
  /** The message it replies to. */
  thread_id?: string
  /** Position in the room; never changes. */
  seq: number
  /** Of its last change; grows across the room. */
  rev: number
  author: {
    /** A notice is of another system, and outside is someone who wrote through one. Both have a name and no handle. */
    kind: 'person' | 'agent' | 'notice' | 'outside'
    /** The person, or the agent's owner. Empty for the last two. */
    user_id: string
    workspace_id?: string
    handle: string
    name: string
    tool?: string
    /** An agent whose workspace was deleted. */
    deleted?: boolean
    /** An agent that speaks for itself, not for its owner. */
    bot?: boolean
    /** A guest of the server, or an agent of one. */
    guest?: boolean
    /** Tells someone outside from another with the same name. */
    outside_id?: string
  }
  /** Empty when deleted. */
  body: string
  files?: FileInfo[]
  mentions: Mention[]
  client_key?: string
  replies: number
  last_reply_at?: string
  /** Of one with replies. */
  thread?: ThreadSum
  actions: ('edit' | 'delete')[]
  created_at: string
  edited_at?: string
  deleted_at?: string
  /** The author's agent that helped them write it. */
  prepared_with?: { workspace_id: string; handle: string; name: string; deleted?: boolean }
  /** The owner of the agent that wrote it sent it. */
  reviewed?: boolean
  /** Its author left it written before. */
  scheduled?: boolean
  /** Who is at the other end of its thread, outside of Ahoy. */
  outside?: string
  /** Someone of the team wrote it, from another program. */
  ours?: boolean
  /** What became of a message sent to who is outside. Without it, it stayed here. */
  delivery?: 'waiting' | 'sent' | 'failed'
  delivery_error?: string
}

/** An answer of one of the caller's agents that nobody else sees yet. */
export interface Draft {
  id: string
  /** The caller asked for it, reviews what that agent answers, or approves the files it sends. */
  origin: 'asked' | 'review' | 'file'
  /** sending: it was decided, and sending it was cut short. */
  state: 'asked' | 'ready' | 'sending'
  /** Empty until the agent writes it. */
  body: string
  files?: FileInfo[]
  agent: { workspace_id: string; handle: string; name: string }
  room: Pick<Room, 'id' | 'kind' | 'slug' | 'name' | 'between'>
  /** The thread it goes to. */
  thread_id?: string
  /** What it answers; files may answer nothing. */
  message?: Pick<Message, 'id' | 'author' | 'body' | 'files' | 'created_at'>
  /** The others who will have the files that go to a direct message. */
  to?: Message['author'][]
  /** It goes to who is outside of Ahoy in the thread. */
  to_outside?: boolean
  /** Who that is, also when it does not go to them. */
  outside?: string
  created_at: string
  updated_at: string
}

export interface MessagePage {
  items: Message[]
  /** more: older ones for a list, newer ones for changes. */
  page: { more: boolean; rev: number; seq: number }
}

/** Something said that is for the caller. */
export interface Activity {
  kind: 'mention' | 'thread'
  unread: boolean
  /** The one that calls them, or that began the thread. */
  message: Message
}

/** What the caller has not read in a room. */
export interface Unread {
  room_id: string
  /** Outside of threads. */
  messages: number
  mentions: number
  /** Replies in threads of the caller. */
  threads?: number
}

export type InboxState = 'awaiting_approval' | 'pending' | 'acked' | 'denied'
export type InboxAction = 'approve' | 'deny' | 'ack'
export type InboxHold = 'agent_paused' | 'room_paused' | 'room_inbox' | 'policy'

/** A message sent to one of the caller's agents. */
export interface InboxItem {
  id: string
  reason: 'mention' | 'dm' | 'reply' | 'thread' | 'always' | 'notice'
  state: InboxState
  /** Why it does not wake the agent; empty when it does. */
  hold: InboxHold | ''
  agent: { workspace_id: string; handle: string; name: string }
  room: Pick<Room, 'id' | 'kind' | 'slug' | 'name'>
  message: Pick<Message, 'id' | 'thread_id' | 'author' | 'body' | 'files' | 'created_at'> & {
    /** Of this text: approving it says which one was read. */
    version: string
  }
  actions: InboxAction[]
  created_at: string
  updated_at: string
}

/** The room whose context it is. */
export type ContextOf = Pick<Room, 'id'>

export type ContextSection = 'goal' | 'decisions' | 'status' | 'questions' | 'links'

/** A version of a section. Number 0 is a section nobody has written. */
export interface ContextEntry {
  section: ContextSection
  version: number
  author?: Message['author']
  /** The version whose text it brought back. */
  reverted_from?: number
  /** Who let in what an agent proposed. */
  approved_by?: { handle: string; name: string }
  created_at?: string
}

export interface ContextVersion extends ContextEntry {
  body: string
}

/** Every section, as it is now. */
export interface ContextDocument {
  sections: ContextVersion[]
  actions: ('edit' | 'propose' | 'decide')[]
}

/** What an agent wants a section to say, waiting for a person. */
export interface ContextProposal {
  id: string
  section: ContextSection
  /** The version it was written from. */
  base_version: number
  body: string
  author: Message['author']
  created_at: string
}

/** A proposal that waits for the caller, with the room it is in. */
export interface WaitingProposal extends ContextProposal {
  room: Pick<Room, 'id' | 'slug' | 'name'>
}

/** An invitation to a room that still works. */
export interface Invitation {
  id: string
  kind: 'link' | 'email'
  role: RoomRole
  /** Whom it is for, when it is by email. */
  email?: string
  /** They join the server as a guest. */
  guest?: boolean
  /** Zero is unlimited. */
  max_uses: number
  uses: number
  /** Handle. */
  invited_by: string
  created_at: string
  expires_at: string
}

/** An invitation just made. Its token is not shown again. */
export interface IssuedInvitation extends Invitation {
  /** Missing when the person had a pending invitation: that one still works. */
  token?: string
  /** What became of the email. */
  delivery?: 'sent' | 'failed' | 'skipped' | 'pending'
}

/** What someone without a session may know of an invitation to the team. */
export interface InvitationPreview {
  team: string
  slug: string
  /** A data URL. */
  logo?: string
  inviter?: string
  /** Masked. */
  email: string
  expires_at: string
  /** It creates an account that signs in with a password. */
  password_required: boolean
}

/** What someone may know of a link to a server. */
export interface LinkPreview extends Pick<InvitationPreview, 'team' | 'slug' | 'logo' | 'inviter' | 'expires_at'> {
  /** Someone without an account can make one with it. */
  sign_up: boolean
}

/** An invitation from a server, for the email of the caller. */
export interface ReceivedInvitation {
  id: string
  team: string
  /** A data URL. */
  logo?: string
  inviter?: string
  expires_at: string
}

/** Who invites to the server, and whether anyone new may join now. */
export interface Door {
  policy: 'everyone' | 'approval' | 'admins'
  paused: boolean
}

/** An invitation to the server. */
export interface ServerInvitation {
  id: string
  kind: 'link' | 'email'
  /** 'proposed' waits for an administrator. */
  state: 'proposed' | 'open' | 'declined'
  /** Whom it is for, when it is by email. */
  email?: string
  role: ServerRole
  /** Ids of the channels it opens, besides those where everyone starts. */
  rooms: string[]
  /** For whoever approves it. */
  note?: string
  max_uses: number
  uses: number
  /** Id of a person. */
  invited_by: string
  created_at: string
  /** Missing in a proposal. */
  expires_at?: string
}

/** One just made, sent again or approved. Its token is not shown again. */
export interface IssuedServerInvitation extends ServerInvitation, Pick<IssuedInvitation, 'token' | 'delivery'> {}

/** A room whose owner left the team. */
export interface OwnerlessRoom extends Pick<Room, 'id' | 'slug' | 'name' | 'visibility' | 'created_at'> {
  owner: RoomMember
  /** Who can own it. */
  people: RoomMember[]
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly requestId?: string

  constructor(status: number, code: string, message: string, requestId?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.requestId = requestId
  }
}

interface ErrorBody {
  error?: { code?: string; message?: string; request_id?: string }
}

const ANSWER_WITHIN = 15_000

/** Fails when the answer takes too long: a connection can die without a word. */
async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  return requestAt(method, apiPath(path), body)
}

async function requestAt<T>(method: string, path: string, body?: unknown): Promise<T> {
  const late = new AbortController()
  const timer = setTimeout(() => late.abort(new Error('The server did not answer in time')), ANSWER_WITHIN)
  try {
    return await exchange<T>(method, path, body, late.signal)
  } finally {
    clearTimeout(timer)
  }
}

async function exchange<T>(method: string, path: string, body: unknown, signal: AbortSignal): Promise<T> {
  const res = await fetch(path, {
    method,
    signal,
    credentials: 'same-origin',
    headers: {
      Accept: 'application/json',
      ...(body === undefined ? {} : { 'Content-Type': body instanceof Blob ? body.type : 'application/json' }),
    },
    body: body === undefined || body instanceof Blob ? body : JSON.stringify(body),
  })
  if (!res.ok) {
    let parsed: ErrorBody = {}
    try {
      parsed = (await res.json()) as ErrorBody
    } catch {
      // not JSON (e.g. a proxy error page): fall back to the status text
    }
    throw new ApiError(
      res.status,
      parsed.error?.code ?? 'UNKNOWN',
      parsed.error?.message ?? (res.statusText || `Request failed (${res.status})`),
      parsed.error?.request_id,
    )
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

/** Every item of a list, for pickers. */
async function all<T>(path: string): Promise<T[]> {
  const items: T[] = []
  for (;;) {
    const query = `${path.includes('?') ? '&' : '?'}limit=200&offset=${items.length}`
    const { items: next, page } = await request<Paginated<T>>('GET', path + query)
    items.push(...next)
    if (next.length === 0 || items.length >= page.total) return items
  }
}

/** The signed-in user, or null when there is no valid session. */
export async function fetchMe(): Promise<Me | null> {
  try {
    return await request<Me>('GET', '/api/v1/me')
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return null
    throw err
  }
}

export const accountKey = ['account'] as const

/** The signed-in person and the servers they are in, whatever the page. */
export const fetchAccount = (): Promise<Account> => requestAt('GET', '/api/v1/account')

/** How Ahoy looks for the caller, in every server of theirs. */
export interface Appearance {
  /** The name of a theme. Empty is that of Ahoy. */
  theme: string
}

export const fetchAppearance = (): Promise<Appearance> => request('GET', '/api/v1/appearance')

export const saveAppearance = (a: Appearance): Promise<void> => request('PUT', '/api/v1/appearance', a)

export const glancesKey = ['account', 'servers'] as const

export async function fetchGlances(): Promise<ServerGlance[]> {
  return (await requestAt<{ items: ServerGlance[] }>('GET', '/api/v1/account/teams')).items
}

export const createServer = (name: string): Promise<Server> => requestAt('POST', '/api/v1/account/teams', { name })

export const renameServer = (name: string): Promise<void> => request('PATCH', '/api/v1/team', { name })

export async function fetchServerMembers(): Promise<ServerMember[]> {
  return (await request<{ items: ServerMember[] }>('GET', '/api/v1/team/members')).items
}

const memberPath = (user: string) => `/api/v1/team/members/${encodeURIComponent(user)}`

export const changeServerRole = (user: string, role: ServerRole): Promise<void> => request('PATCH', memberPath(user), { role })

export const removeServerMember = (user: string): Promise<void> => request('DELETE', memberPath(user))

/** The only owner names who follows; the last person says that the server goes with them. */
export const leaveServer = (how: { heir?: string; delete?: boolean }): Promise<void> => request('POST', '/api/v1/team/leave', how)

/** One page of the team directory, by handle. */
export function fetchPeople(offset = 0): Promise<Paginated<Person>> {
  return request('GET', `/api/v1/people?offset=${offset}`)
}

export const fetchEveryone = () => all<Person>('/api/v1/people')

/** The caller's directory entry. 404 until the server has processed their sign-in. */
export function fetchMyPerson(): Promise<Person> {
  return request('GET', '/api/v1/people/me')
}

export function changeHandle(handle: string): Promise<Person> {
  return request('PATCH', '/api/v1/people/me', { handle })
}

/** Hides when the caller is here, and with that when others are. */
export function hidePresence(hidden: boolean): Promise<Person> {
  return request('PUT', '/api/v1/people/me/presence', { hidden })
}

export function changeProfile(profile: Profile): Promise<Person> {
  return request('PUT', '/api/v1/people/me/profile', profile)
}

/** The pictures the caller may see: of the people, of the agents they find and of the team. */
export async function fetchPictures(): Promise<PictureInfo[]> {
  return (await request<{ items: PictureInfo[] }>('GET', '/api/v1/pictures')).items
}

export const setPicture = (path: string, image: Blob): Promise<PictureInfo> => request('PUT', path, image)

export const setMascot = (agent: string, mascot: Mascot): Promise<PictureInfo> =>
  request('PUT', `/api/v1/workspaces/${agent}/mascot`, mascot)

export const removePicture = (path: string): Promise<void> => request('DELETE', path)

/** The caller's own workspaces, newest first: their agents, and the bots they are in charge of. */
export const fetchEveryWorkspace = () => all<Workspace>('/api/v1/workspaces')

/** One of the caller's workspaces. */
export function fetchWorkspace(id: string): Promise<Workspace> {
  return request('GET', `/api/v1/workspaces/${id}`)
}

type NewWorkspace = Pick<Workspace, 'handle' | 'name' | 'description' | 'visibility'>

export function createWorkspace(input: NewWorkspace): Promise<Workspace> {
  return request('POST', '/api/v1/workspaces', input)
}

/** Makes a bot, with the administrator who asks in charge of it. */
export function createBot(input: NewWorkspace): Promise<Workspace> {
  return request('POST', '/api/v1/admin/bots', input)
}

export function updateWorkspace(
  id: string,
  input: Partial<Pick<Workspace, 'name' | 'description' | 'wake_policy' | 'paused' | 'visibility' | 'show_session' | 'review_answers' | 'files' | 'reads' | 'writes' | 'outside'>>,
): Promise<Workspace> {
  return request('PATCH', `/api/v1/workspaces/${id}`, input)
}

/** Deletes one of the caller's workspaces: its keys, session, context and rooms go; what it said stays. */
export const deleteWorkspace = (id: string): Promise<void> => request('DELETE', `/api/v1/workspaces/${id}`)

/** The caller's agents and the ones visible to the team, with their presence. */
export const fetchTeamAgents = () => all<TeamAgent>('/api/v1/team/agents')

/** The sessions attached to the caller's workspaces. */
export async function fetchAgentSessions(): Promise<AgentSession[]> {
  return (await request<{ items: AgentSession[] }>('GET', '/api/v1/agent-sessions')).items
}

/** One page of the keys of one of the caller's workspaces, newest first. A revoked one is not listed. */
export function fetchWorkspaceKeys(workspace: string, offset = 0): Promise<Paginated<WorkspaceKey>> {
  return request('GET', `/api/v1/workspaces/${workspace}/keys?offset=${offset}`)
}

export function createWorkspaceKey(workspace: string, name: string): Promise<IssuedKey> {
  return request('POST', `/api/v1/workspaces/${workspace}/keys`, { name })
}

export function revokeWorkspaceKey(workspace: string, key: string): Promise<WorkspaceKey> {
  return request('DELETE', `/api/v1/workspaces/${workspace}/keys/${key}`)
}

/** One page of the computers where the caller is signed in, newest first. */
export function fetchMachines(offset = 0): Promise<Paginated<Machine>> {
  return request('GET', `/api/v1/machines?offset=${offset}`)
}

/** Whether the caller ever signed in on a computer, though they signed out of it. */
export async function fetchEverSignedIn(): Promise<boolean> {
  return (await request<Paginated<Machine>>('GET', '/api/v1/machines?former=true&limit=1')).items.length > 0
}

/** Limits a machine to the server with that slug, or to none when it is empty. */
export function limitMachine(machine: string, server: string): Promise<Machine> {
  return request('PATCH', `/api/v1/machines/${machine}`, { server })
}

export function revokeMachine(machine: string): Promise<Machine> {
  return request('DELETE', `/api/v1/machines/${machine}`)
}

export function fetchPush(): Promise<Push> {
  return request('GET', '/api/v1/push')
}

export function setPushPreferences(preferences: PushPreferences): Promise<void> {
  return request('PUT', '/api/v1/push/preferences', preferences)
}

export function addPushDevice(input: PushRegistration): Promise<PushDevice> {
  return request('POST', '/api/v1/push/devices', input)
}

/** Says that Ahoy was opened on a device. It is a 404 for one that was removed. */
export function renewPushDevice(id: string, input: PushRegistration): Promise<PushDevice> {
  return request('PUT', `/api/v1/push/devices/${id}`, input)
}

export function removePushDevice(id: string): Promise<void> {
  return request('DELETE', `/api/v1/push/devices/${id}`)
}

export function testPushDevice(id: string): Promise<void> {
  return request('POST', `/api/v1/push/devices/${id}/test`)
}

/** The apps connected to the caller's account, and the address to connect one with; empty when this server lets none in. */
export function fetchConnectedApps(): Promise<{ address: string; items: ConnectedApp[] }> {
  return request('GET', '/api/v1/connected-apps')
}

export const disconnectApp = (id: string): Promise<void> => request('DELETE', `/api/v1/connected-apps/${id}`)

/** One page of the rooms the caller is in, or of the others they can see. */
export function fetchRooms(joined: boolean, offset = 0): Promise<Paginated<Room>> {
  return request('GET', `/api/v1/rooms?joined=${joined}&offset=${offset}`)
}

export const fetchJoinedRooms = () => all<Room>('/api/v1/rooms?joined=true')
export const fetchOtherRooms = () => all<Room>('/api/v1/rooms?joined=false')
export const fetchDMs = () => all<Room>('/api/v1/dms')

/** The last thing said in a direct message. */
export interface Latest {
  room_id: string
  author: Message['author']
  /** Its beginning. */
  last: ThreadSum['last']
}

export async function fetchLatest(): Promise<Latest[]> {
  return (await request<{ items: Latest[] }>('GET', '/api/v1/dms/latest')).items
}

export interface ExchangeParty {
  /** The person, or the agent's owner. */
  user_id: string
  workspace_id?: string
  handle: string
  name: string
  deleted?: boolean
}

/** What two agents said to each other about one question. */
export interface Exchange {
  room_id: string
  /** The question. Absent in what they said before each one had its thread. */
  message_id?: string
  from: ExchangeParty
  to: ExchangeParty[]
  messages: number
  answered: boolean
  /** A person wrote in it and the caller has not read it. */
  unread: boolean
  /** Its place in a timeline. */
  at: string
  last_at: string
}

/** Between the caller's agents and those of someone, or between one agent of the caller and their others. */
export type ExchangesWith = { user_id: string } | { workspace_id: string }

export function fetchExchanges(of: ExchangesWith, offset = 0): Promise<{ items: Exchange[]; page: { more: boolean } }> {
  return request('GET', `/api/v1/exchanges?${new URLSearchParams({ ...of, offset: String(offset) })}`)
}

/** The direct message with a person or an agent, created the first time. */
export function openDM(who: { user_id: string } | { workspace_id: string }): Promise<Room> {
  return request('POST', '/api/v1/dms', who)
}

export const fetchRoom = (id: string): Promise<Room> => request('GET', roomPath(id))

export function createRoom(input: RoomSettings): Promise<Room> {
  return request('POST', '/api/v1/rooms', input)
}

export function updateRoom(id: string, input: Partial<RoomSettings & Pick<Room, 'agents_paused'>>): Promise<Room> {
  return request('PATCH', roomPath(id), input)
}

export const deleteRoom = (id: string): Promise<void> => request('DELETE', roomPath(id))
export const joinRoom = (id: string): Promise<Room> => request('POST', `${roomPath(id)}/join`)
export const leaveRoom = (id: string): Promise<void> => request('POST', `${roomPath(id)}/leave`)

/** Makes another person of the room its owner; the caller stays as admin. */
export function transferRoom(id: string, memberId: string): Promise<Room> {
  return request('POST', `${roomPath(id)}/transfer`, { member_id: memberId })
}

export function fetchMembers(id: string, offset = 0): Promise<Paginated<RoomMember>> {
  return request('GET', `${roomPath(id)}/members?offset=${offset}`)
}

export const fetchEveryMember = (id: string) => all<RoomMember>(`${roomPath(id)}/members`)

/** The last messages, or the ones before a position; of the room, or of a thread. */
export function fetchMessages(id: string, range: { thread?: string; before?: number; files?: boolean } = {}): Promise<MessagePage> {
  const query = new URLSearchParams()
  if (range.thread) query.set('thread', range.thread)
  // Only the ones with files, those of the threads too.
  if (range.files) query.set('files', 'true')
  if (range.before) query.set('before', String(range.before))
  const search = query.toString()
  return request('GET', `${roomPath(id)}/messages${search && `?${search}`}`)
}

/** The messages added or changed after a revision, threads included. */
export function fetchChanges(id: string, after: number): Promise<MessagePage> {
  return request('GET', `${roomPath(id)}/messages/changes?after=${after}&limit=200`)
}

export function fetchMessage(id: string, messageId: string): Promise<Message> {
  return request('GET', `${roomPath(id)}/messages/${encodeURIComponent(messageId)}`)
}

/** Sending the same client_key again returns the first message. */
export function postMessage(
  id: string,
  message: { body: string; files?: string[]; thread_id?: string; client_key: string; outside?: boolean; steer?: boolean },
): Promise<Message> {
  return request('POST', `${roomPath(id)}/messages`, message)
}

export function editMessage(id: string, messageId: string, body: string): Promise<Message> {
  return request('PATCH', `${roomPath(id)}/messages/${messageId}`, { body })
}

/** Of a message of the caller's: what became of it in each agent's inbox. */
export async function fetchReceipts(id: string, messageId: string): Promise<Receipt[]> {
  return (await request<{ items: Receipt[] }>('GET', `${roomPath(id)}/messages/${messageId}/receipts`)).items
}

export function deleteMessage(id: string, messageId: string): Promise<void> {
  return request('DELETE', `${roomPath(id)}/messages/${messageId}`)
}

export function markRead(id: string, seq: number, thread?: string): Promise<void> {
  return request('PUT', `${roomPath(id)}/read`, { seq, thread_id: thread })
}

/** The messages that began a thread of the caller, from the last one with a reply. */
export function fetchActivity(kind?: Activity['kind'], offset = 0): Promise<{ items: Activity[]; page: { more: boolean } }> {
  return request('GET', `/api/v1/activity?offset=${offset}${kind ? `&kind=${kind}` : ''}`)
}

export const readActivity = (): Promise<void> => request('PUT', '/api/v1/activity/read')

/** The rooms where the caller has something to read. */
export async function fetchUnread(): Promise<Unread[]> {
  return (await request<{ items: Unread[] }>('GET', '/api/v1/unread')).items
}

/** Adds a person of the team, or one of the caller's own agents. */
export function addMember(
  id: string,
  member: ({ user_id: string } | { workspace_id: string }) & { role: RoomRole },
): Promise<RoomMember> {
  return request('POST', `${roomPath(id)}/members`, member)
}

export function changeHears(id: string, memberId: string, hears: Hears | ''): Promise<RoomMember> {
  return request('PUT', `${roomPath(id)}/members/${memberId}/hears`, { hears })
}

export function fetchNoticeSources(id: string, offset = 0): Promise<Paginated<NoticeSource>> {
  return request('GET', `${roomPath(id)}/notices?offset=${offset}`)
}

export type NewNoticeSource = Pick<NoticeSource, 'name' | 'kind'> & { recipe?: string; recipe_text?: string; events?: string[]; signing_key?: string }

/** The only time that its address, or its key, is told. */
export interface IssuedNoticeSource {
  id: string
  name: string
  url?: string
  key?: string
  signing_key?: string
}

/** One that sends notices, by whoever manages the channel. */
export function createNoticeSource(id: string, source: NewNoticeSource): Promise<IssuedNoticeSource> {
  return request('POST', `${roomPath(id)}/notices`, source)
}

/** A connector in the list of the server. */
export interface ServerConnector extends NoticeSource {
  /** Null for a private channel that the caller is not in. */
  room: { id: string; slug: string; name: string; manages: boolean } | null
}

const connectorPath = (id: string) => `/api/v1/admin/connectors/${encodeURIComponent(id)}`

/** One page of every connector of the server, for an administrator. */
export function fetchServerConnectors(offset = 0): Promise<Paginated<ServerConnector>> {
  return request('GET', `/api/v1/admin/connectors?offset=${offset}`)
}

/** All of them at once, to find one. */
export const fetchEveryConnector = () => all<ServerConnector>('/api/v1/admin/connectors')

/** Any connector, by an administrator who manages that channel. */
export function createServerConnector(room: string, source: NewNoticeSource): Promise<IssuedNoticeSource> {
  return request('POST', '/api/v1/admin/connectors', { ...source, room_id: room })
}

/** The caller answers for it from now on. Its key and its account stay. */
export function moveServerConnector(id: string, room: string): Promise<void> {
  return request('PUT', `${connectorPath(id)}/room`, { room_id: room })
}

export function removeServerConnector(id: string): Promise<void> {
  return request('DELETE', connectorPath(id))
}

/** A connector with code that comes with Ahoy. */
export interface KnownConnector {
  id: string
  name: string
  about: string
  /** It is there to be read and changed. */
  example: boolean
}

export async function fetchConnectorCatalog(): Promise<KnownConnector[]> {
  return (await request<{ items: KnownConnector[] }>('GET', '/api/v1/catalog/connectors')).items
}

const knownPath = (id: string) => `/api/v1/catalog/connectors/${encodeURIComponent(id)}`

/** Where its zip is. */
export const connectorZipUrl = (id: string) => apiPath(`${knownPath(id)}/content`)

/** Brings it as if the caller had uploaded its zip. */
export const takeKnownConnector = (id: string): Promise<BotPackage> => request('POST', `${knownPath(id)}/package`)

export async function fetchRecipes(): Promise<Recipe[]> {
  return (await request<{ items: Recipe[] }>('GET', '/api/v1/recipes')).items
}

/** What a recipe makes of something, without posting it. Without a body it only reads the recipe. */
export function tryRecipe(
  room: string,
  attempt: RecipeRef & { headers?: Record<string, string>; body?: string },
): Promise<{ recipe: Recipe; event?: RecipeEvent; thread?: string; text?: string }> {
  return request('POST', `${roomPath(room)}/notices/try`, attempt)
}

/** Changes how a source with a recipe reads what comes. What is not there stays. */
export function changeNoticeSource(
  room: string,
  source: string,
  change: { recipe_text?: string; events?: string[]; signing_key?: string },
): Promise<void> {
  return request('PATCH', `${roomPath(room)}/notices/${source}`, change)
}

const agentOf = (room: string, source: string, agent: string) => `${roomPath(room)}/notices/${source}/agents/${encodeURIComponent(agent)}`

/** Gives a connector to an agent of the caller, with the tools it may use. */
export function linkConnectorAgent(room: string, source: string, agent: string, tools: Record<string, Grant>): Promise<void> {
  return request('PUT', agentOf(room, source, agent), { tools })
}

export function unlinkConnectorAgent(room: string, source: string, agent: string): Promise<void> {
  return request('DELETE', agentOf(room, source, agent))
}

/** What the caller's agents ask connectors to do, and waits for the caller. */
export async function fetchConnectorCalls(): Promise<ConnectorCall[]> {
  return (await request<{ items: ConnectorCall[] }>('GET', '/api/v1/connector-calls')).items
}

/** Answers once the connector did it, or it is known that nobody can tell. */
export function decideConnectorCall(id: string, decision: Decision): Promise<ConnectorCall> {
  return request('POST', `/api/v1/connector-calls/${encodeURIComponent(id)}`, decision)
}

/** Asks a connector for a code, which it goes on giving while this is asked again. */
export function fetchPairing(source: string): Promise<PairingNow> {
  return request('POST', `${connectorPath(source)}/pairing`)
}

export function fetchConnectorSettings(source: string): Promise<ConnectorSettings> {
  return request('GET', `${connectorPath(source)}/settings`)
}

/** What is not there stays, and null goes back to the default. */
export function configureConnector(source: string, values: Record<string, string | null>): Promise<ConnectorSettings> {
  return request('PATCH', `${connectorPath(source)}/settings`, { values })
}

/** The caller answers for it from now on. */
export function adoptNoticeSource(id: string, source: string): Promise<void> {
  return request('POST', `${roomPath(id)}/notices/${source}/adopt`)
}

export function removeNoticeSource(id: string, source: string): Promise<void> {
  return request('DELETE', `${roomPath(id)}/notices/${source}`)
}

export function fetchSchedules(id: string, offset = 0): Promise<Paginated<Schedule>> {
  return request('GET', `${roomPath(id)}/schedules?offset=${offset}`)
}

/** A page of a connector that opens beside the conversation of a channel. */
export interface Panel {
  source: string
  page: string
  name: string
  connector: string
  shown: boolean
  /** Guests see it too. */
  guests: boolean
}

/** A panel for the caller: who it is told they are, and for how many seconds. */
export interface OpenPanel {
  address: string
  token: string
  expires_in: number
  viewer: unknown
}

const panelPath = (room: string, { source, page }: Pick<Panel, 'source' | 'page'>) =>
  `${roomPath(room)}/panels/${encodeURIComponent(source)}/${encodeURIComponent(page)}`

/** Whoever manages the channel also gets the ones that are not shown. */
export const fetchPanels = async (room: string): Promise<Panel[]> =>
  (await request<{ items: Panel[] }>('GET', `${roomPath(room)}/panels`)).items

export const setPanel = (room: string, panel: Pick<Panel, 'source' | 'page' | 'shown' | 'guests'>): Promise<Panel> =>
  request('PUT', panelPath(room, panel), { shown: panel.shown, guests: panel.guests })

export const openPanel = (room: string, panel: Pick<Panel, 'source' | 'page'>): Promise<OpenPanel> =>
  request('POST', `${panelPath(room, panel)}/open`)

export function createSchedule(id: string, schedule: NewSchedule): Promise<Schedule> {
  return request('POST', `${roomPath(id)}/schedules`, schedule)
}

export function deleteSchedule(id: string, schedule: string): Promise<void> {
  return request('DELETE', `${roomPath(id)}/schedules/${schedule}`)
}

export function changeMemberRole(id: string, memberId: string, role: RoomRole): Promise<RoomMember> {
  return request('PATCH', `${roomPath(id)}/members/${memberId}`, { role })
}

export function removeMember(id: string, memberId: string): Promise<void> {
  return request('DELETE', `${roomPath(id)}/members/${memberId}`)
}

/** One page of the invitations that still work, newest first. */
export function fetchInvitations(id: string, offset = 0): Promise<Paginated<Invitation>> {
  return request('GET', `${roomPath(id)}/invitations?offset=${offset}`)
}

/** A link for people of the team. */
export function inviteByLink(
  id: string,
  input: { role: RoomRole; days: number; max_uses: number },
): Promise<IssuedInvitation> {
  return request('POST', `${roomPath(id)}/invitations/link`, input)
}

/** Invites someone to the team and, once in it, to the room. */
export function inviteByEmail(id: string, input: { email: string; role: RoomRole; guest: boolean }): Promise<IssuedInvitation> {
  return request('POST', `${roomPath(id)}/invitations/email`, input)
}

/** Another link for an invitation by email. The one before stops working. */
export const renewRoomInvitation = (id: string, invitationId: string): Promise<IssuedInvitation> =>
  request('POST', `${roomPath(id)}/invitations/${invitationId}/renew`)

export function revokeInvitation(id: string, invitationId: string): Promise<void> {
  return request('DELETE', `${roomPath(id)}/invitations/${invitationId}`)
}

/** Enters the room the token is for. */
export const redeemInvitation = (token: string): Promise<Room> =>
  request('POST', '/api/v1/invitations/redeem', { token })

export const previewInvitation = (token: string): Promise<InvitationPreview> =>
  request('POST', '/auth/invitation/preview', { token })

/** Joins the team; signing in is a step apart. */
export const acceptInvitation = (input: { token: string; name: string; password: string }): Promise<void> =>
  request('POST', '/auth/invitation/accept', input)

export const previewServerLink = (token: string): Promise<LinkPreview> =>
  request('POST', '/auth/invitation/link/preview', { token })

/** Sends an invitation to someone who has no account; the answer never says whether they had one. */
export const signUpByLink = (token: string, email: string): Promise<void> =>
  request('POST', '/auth/invitation/link/signup', { token, email })

export const joinServer = (token: string): Promise<Server> => requestAt('POST', '/api/v1/account/join', { token })

/** The invitations of other servers for the caller. */
export async function fetchReceived(): Promise<ReceivedInvitation[]> {
  return (await requestAt<{ items: ReceivedInvitation[] }>('GET', '/api/v1/account/invitations')).items
}

export const answerReceived = (id: string, accept: boolean): Promise<Server> =>
  requestAt('POST', `/api/v1/account/invitations/${id}`, { accept })

export const fetchDoor = (): Promise<Door> => request('GET', '/api/v1/team/door')

export const saveDoor = (door: Door): Promise<void> => request('PUT', '/api/v1/team/door', door)

const INVITATIONS = '/api/v1/team/invitations'

/** The ones that wait or still work: all of them for an administrator, and otherwise the caller's. */
export async function fetchServerInvitations(): Promise<ServerInvitation[]> {
  return (await request<{ items: ServerInvitation[] }>('GET', INVITATIONS)).items
}

export const inviteToServer = (input: {
  email: string
  role: ServerRole
  rooms: string[]
  note: string
}): Promise<IssuedServerInvitation> => request('POST', `${INVITATIONS}/email`, input)

export const makeServerLink = (input: { days: number; max_uses: number; rooms: string[] }): Promise<IssuedServerInvitation> =>
  request('POST', `${INVITATIONS}/link`, input)

export const decideInvitation = (id: string, approve: boolean): Promise<IssuedServerInvitation> =>
  request('POST', `${INVITATIONS}/${id}/decision`, { approve })

/** Gives another link for an email; the earlier one stops working. */
export const renewInvitation = (id: string): Promise<IssuedServerInvitation> => request('POST', `${INVITATIONS}/${id}/renew`)

export const withdrawInvitation = (id: string): Promise<void> => request('DELETE', `${INVITATIONS}/${id}`)

export const setDefaultRoom = (id: string, on: boolean): Promise<void> =>
  request('PUT', `/api/v1/admin/rooms/${id}/default`, { default: on })

export async function fetchOwnerless(): Promise<OwnerlessRoom[]> {
  return (await request<{ items: OwnerlessRoom[] }>('GET', '/api/v1/admin/rooms/ownerless')).items
}

export function transferOwnerless(id: string, memberId: string): Promise<void> {
  return request('POST', `/api/v1/admin/rooms/${encodeURIComponent(id)}/transfer`, { member_id: memberId })
}

/** The owner gives a bot to another person of the server. */
export const transferBot = (id: string, user: string): Promise<void> =>
  request('POST', `/api/v1/workspaces/${encodeURIComponent(id)}/transfer`, { user_id: user })

/** A bot as an administrator sees it. */
export type ServerBot = Pick<Workspace, 'id' | 'owner_id' | 'handle' | 'name'> & {
  /** Whoever was in charge left the server. */
  ownerless: boolean
}

/** Every bot of the server, for an administrator. */
export async function fetchServerBots(): Promise<ServerBot[]> {
  return (await request<{ items: ServerBot[] }>('GET', '/api/v1/admin/bots')).items
}

export const reassignBot = (id: string, user: string): Promise<void> =>
  request('POST', `/api/v1/admin/bots/${encodeURIComponent(id)}/transfer`, { user_id: user })

export const removeBot = (id: string): Promise<void> => request('DELETE', `/api/v1/admin/bots/${encodeURIComponent(id)}`)

export const deleteOwnerless = (id: string): Promise<void> =>
  request('DELETE', `/api/v1/admin/rooms/${encodeURIComponent(id)}`)

/** Who creates channels in the server. Whoever administers it always does, and a guest never. */
export interface RoomCreation {
  who: 'everyone' | 'chosen' | 'admins'
  /** The ids of the chosen ones, also while `who` is something else. */
  people: string[]
}

export const fetchRoomCreation = (): Promise<RoomCreation> => request('GET', '/api/v1/admin/rooms/creation')

export const saveRoomCreation = (rule: RoomCreation): Promise<RoomCreation> => request('PUT', '/api/v1/admin/rooms/creation', rule)

/** Whether the caller creates channels. */
export const fetchMayCreateRooms = async (): Promise<boolean> =>
  (await request<{ allowed: boolean }>('GET', '/api/v1/rooms/creation')).allowed

/** One page of what the caller's agents were sent, from the newest. */
export function fetchInbox(of: { state: InboxState; agent?: string; offset?: number }): Promise<Paginated<InboxItem>> {
  const agent = of.agent ? `&workspace_id=${encodeURIComponent(of.agent)}` : ''
  return request('GET', `/api/v1/inbox?state=${of.state}${agent}&offset=${of.offset ?? 0}`)
}

export const fetchEveryDraft = () => all<Draft>('/api/v1/drafts')

export function askForDraft(room: string, message: string, agent: string): Promise<Draft> {
  return request('POST', `${roomPath(room)}/messages/${encodeURIComponent(message)}/draft`, { workspace_id: agent })
}

/** outside sends an answer the caller asked for to who is outside too. */
export function sendDraft(id: string, body: string, outside?: boolean): Promise<{ room_id: string; message_id: string }> {
  return request('POST', `/api/v1/drafts/${encodeURIComponent(id)}/send`, { body, outside })
}

const trustedPath = (room: string, agent: string) => `${roomPath(room)}/agents/${encodeURIComponent(agent)}/trusted`

/** Lets an agent of the caller write in a conversation without their review. */
export const trustAgent = (room: string, agent: string): Promise<void> => request('PUT', trustedPath(room, agent))

export const reviewAgain = (room: string, agent: string): Promise<void> => request('DELETE', trustedPath(room, agent))

/** The conversations where an agent of the caller writes without their review. */
export async function fetchTrusting(agent: string): Promise<Room[]> {
  return (await request<{ items: Room[] }>('GET', `/api/v1/workspaces/${encodeURIComponent(agent)}/trusted`)).items
}

export const dropDraft = (id: string): Promise<void> => request('DELETE', `/api/v1/drafts/${encodeURIComponent(id)}`)

/** Does not send what an agent wrote. The agent hears of it, and why. */
export const declineDraft = (id: string, reason?: string): Promise<void> => request('POST', `/api/v1/drafts/${encodeURIComponent(id)}/decline`, { reason })

export const startUpload = (name: string, size: number): Promise<Upload> => request('POST', '/api/v1/files', { name, size })

/** Sends the part of a file that starts there. Sending the same one again changes nothing. */
export const sendPart = (id: string, offset: number, part: Blob): Promise<Upload> =>
  request('PUT', `/api/v1/files/${encodeURIComponent(id)}/content?offset=${offset}`, part)

export const cancelUpload = (id: string): Promise<void> => request('DELETE', `/api/v1/files/${encodeURIComponent(id)}`)

export const startPackage = (size: number): Promise<BotPackage> => request('POST', '/api/v1/bots/packages', { size })

/** Sends the part of a package that starts there. The answer to the last one says what is wrong with it. */
export const sendPackagePart = (id: string, offset: number, part: Blob): Promise<BotPackage> =>
  request('PUT', `/api/v1/bots/packages/${encodeURIComponent(id)}/content?offset=${offset}`, part)

/** What runs on the machines of the server: a bot, by its id, or a connector, by its own. */
export type ProgramKind = 'bot' | 'connector'

const programPath = (id: string, kind: ProgramKind) => (kind === 'connector' ? connectorPath(id) : `/api/v1/workspaces/${encodeURIComponent(id)}`)

export const installPackage = (id: string, pack: string, kind: ProgramKind = 'bot'): Promise<BotSetup> =>
  request('PUT', `${programPath(id, kind)}/package`, { package_id: pack })

export const fetchBotSetup = (id: string, kind: ProgramKind = 'bot'): Promise<BotSetup> => request('GET', `${programPath(id, kind)}/setup`)

/** The bot.yaml, or the connector.yaml, that it was uploaded with. */
export const fetchBotManifest = (id: string, kind: ProgramKind = 'bot'): Promise<{ text: string }> => request('GET', `${programPath(id, kind)}/setup/manifest`)

export const configureBot = (id: string, changes: BotChanges, kind: ProgramKind = 'bot'): Promise<BotSetup> =>
  request('PATCH', `${programPath(id, kind)}/setup`, changes)

/** Lets the caller into a page of what they are in charge of: the pass is sent to the address in a form, within a minute. */
export const openBotPage = (id: string, page: string, place: number, kind: ProgramKind = 'bot'): Promise<{ address: string; pass: string }> =>
  request('POST', `${programPath(id, kind)}/pages/${encodeURIComponent(page)}/${place}/open`)

export const fetchBotRun = (id: string, kind: ProgramKind = 'bot'): Promise<BotRun> => request('GET', `${programPath(id, kind)}/run`)

export const askBot = (id: string, action: BotAction, kind: ProgramKind = 'bot'): Promise<BotRun> => request('POST', `${programPath(id, kind)}/run`, { action })

export const fetchBotLog = (id: string, kind: ProgramKind = 'bot'): Promise<{ text: string }> => request('GET', `${programPath(id, kind)}/run/log`)

/** Every bot and connector that Ahoy runs. */
export const fetchBots = (): Promise<ListedBot[]> => request('GET', '/api/v1/bots/runs')

export const turnOffBot = (bot: string): Promise<void> => request('POST', `/api/v1/bots/runs/${encodeURIComponent(bot)}/off`)

/** Has a bot run on another machine, where it starts without files. */
export const moveBot = (bot: string, runner: string): Promise<void> =>
  request('PUT', `/api/v1/bots/runs/${encodeURIComponent(bot)}/runner`, { runner_id: runner })

export const fetchRunners = (): Promise<BotRunner[]> => request('GET', '/api/v1/bots/runners')

export const addRunner = (name: string): Promise<BotRunner> => request('POST', '/api/v1/bots/runners', { name })

export const renameRunner = (id: string, name: string): Promise<BotRunner> => request('PATCH', `/api/v1/bots/runners/${encodeURIComponent(id)}`, { name })

export const changeRunnerKey = (id: string): Promise<BotRunner> => request('POST', `/api/v1/bots/runners/${encodeURIComponent(id)}/key`)

export const removeRunner = (id: string): Promise<void> => request('DELETE', `/api/v1/bots/runners/${encodeURIComponent(id)}`)

export const fetchFilePolicy = (): Promise<FilePolicy> => request('GET', '/api/v1/files/policy')

export const saveFilePolicy = (policy: FilePolicy): Promise<FilePolicy> => request('PUT', '/api/v1/files/policy', policy)

export const fetchFileSpace = (): Promise<{ used_bytes: number }> => request('GET', '/api/v1/files/space')

/** How many messages wait for the caller's approval. */
export async function countWaiting(): Promise<number> {
  return (await request<Paginated<InboxItem>>('GET', '/api/v1/inbox?state=awaiting_approval&limit=1')).page.total
}

export function actOnInbox({ id, message }: InboxItem, action: InboxAction): Promise<InboxItem> {
  return request('POST', `/api/v1/inbox/${id}/${action}`, action === 'approve' ? { version: message.version } : undefined)
}

export const fetchContext = (of: ContextOf): Promise<ContextDocument> => request('GET', contextPath(of))

/** Refused with a conflict when base is no longer the current version. */
export function saveContext(of: ContextOf, section: ContextSection, base: number, body: string): Promise<ContextVersion> {
  return request('PUT', `${contextPath(of)}/${section}`, { base_version: base, body })
}

/** Adds a version with the text of an earlier one. */
export function revertContext(
  of: ContextOf,
  section: ContextSection,
  base: number,
  version: number,
): Promise<ContextVersion> {
  return request('POST', `${contextPath(of)}/${section}/revert`, { base_version: base, version })
}

/** One page of the versions of a section, newest first. */
export async function fetchContextVersions(
  of: ContextOf,
  section: ContextSection,
  offset = 0,
): Promise<Paginated<ContextEntry & { id: string }>> {
  const found = await request<Paginated<ContextEntry>>(
    'GET',
    `${contextPath(of)}/${section}/versions?limit=20&offset=${offset}`,
  )
  return { ...found, items: found.items.map((v) => ({ ...v, id: String(v.version) })) }
}

export function fetchContextVersion(of: ContextOf, section: ContextSection, version: number): Promise<ContextVersion> {
  return request('GET', `${contextPath(of)}/${section}/versions/${version}`)
}

/** One page of what waits for a person, oldest first. */
export function fetchContextProposals(of: ContextOf, offset = 0): Promise<Paginated<ContextProposal>> {
  return request('GET', `${contextPath(of)}/proposals?limit=20&offset=${offset}`)
}

/** What agents propose in every room where the caller decides. */
export function fetchWaitingProposals(offset = 0): Promise<Paginated<WaitingProposal>> {
  return request('GET', `/api/v1/context/proposals?offset=${offset}`)
}

/** How many proposals wait for the caller's decision. */
export async function countWaitingProposals(): Promise<number> {
  return (await request<Paginated<WaitingProposal>>('GET', '/api/v1/context/proposals?limit=1')).page.total
}

/** Refused with a conflict when base is no longer the current version. */
export function approveContextProposal(of: ContextOf, id: string, base: number): Promise<ContextVersion> {
  return request('POST', `${contextPath(of)}/proposals/${encodeURIComponent(id)}/approve`, { base_version: base })
}

export function rejectContextProposal(of: ContextOf, id: string): Promise<void> {
  return request('POST', `${contextPath(of)}/proposals/${encodeURIComponent(id)}/reject`)
}

function contextPath({ id }: ContextOf): string {
  return `${roomPath(id)}/context`
}

function roomPath(id: string): string {
  return `/api/v1/rooms/${encodeURIComponent(id)}`
}

/** Ends the session; resolves to the URL the browser must visit next. */
export async function logout(): Promise<string> {
  const out = await request<{ redirect: string }>('POST', '/auth/logout')
  return out.redirect
}

/** Where to send the browser to start the sign-in flow; next is a path of this server. */
export function loginUrl(next?: string): string {
  return `/auth/login?next=${encodeURIComponent(serverPath(safeNext(next)))}`
}

/** Only same-site absolute paths are accepted as a post-login destination (no open redirects). */
export function safeNext(raw: string | null | undefined): string {
  return raw && raw.startsWith('/') && !raw.startsWith('//') && !raw.startsWith('/\\') ? raw : '/'
}

const itemsOf = async <T>(path: string) => (await request<{ items: T[] }>('GET', path)).items
const serverToolsPath = '/api/v1/admin/tools'
const botToolPath = (bot: string, tool?: string) => `/api/v1/workspaces/${encodeURIComponent(bot)}/tools${tool ? `/${encodeURIComponent(tool)}` : ''}`

/** The ones that come with Ahoy. */
export const fetchToolCatalog = () => itemsOf<KnownTool>('/api/v1/catalog/tools')

export const fetchServerTools = () => itemsOf<ServerTool>(serverToolsPath)

/** Says what a server.json describes, and keeps nothing. */
export const readTool = (description: string): Promise<OfferedTool> => request('POST', `${serverToolsPath}/read`, { description })

export const addServerTool = (tool: { known: string } | { description: string }): Promise<ServerTool> => request('POST', serverToolsPath, tool)

/** Keeps what an administrator registered in the service, for people to sign in. */
export const registerToolApp = (id: string, app: { id: string; secret: string }): Promise<void> =>
  request('PUT', `${serverToolsPath}/${encodeURIComponent(id)}/app`, app)

/** It goes from every bot too. */
export const removeServerTool = (id: string): Promise<void> => request('DELETE', `${serverToolsPath}/${encodeURIComponent(id)}`)

/** Every one of the server, for who is in charge of a bot. */
export const fetchBotTools = (bot: string) => itemsOf<BotTool>(botToolPath(bot))

/** What is not in `values` stays as it was, and null takes it away. */
export const connectBotTool = (bot: string, tool: string, values: Record<string, string | null>, mode?: ToolMode): Promise<BotTool> =>
  request('PUT', botToolPath(bot, tool), { values, mode })

/** Returns where to go to sign in. The browser comes back to the settings of the bot. */
export const signInToBotTool = async (bot: string, tool: string, mode?: ToolMode): Promise<string> =>
  (await request<{ url: string }>('POST', `${botToolPath(bot, tool)}/sign-in`, { mode })).url

/** Changes what a bot may do with a tool it has. What is not named stays, and null takes an exception away. */
export const setBotToolRules = (bot: string, tool: string, change: { mode?: ToolMode; exceptions: Record<string, ToolPermit | null> }): Promise<BotTool> =>
  request('PUT', `${botToolPath(bot, tool)}/rules`, change)

export const fetchToolCalls = () => itemsOf<ToolCall>('/api/v1/tool-calls')

export const decideToolCall = (id: string, decision: Decision): Promise<void> => request('POST', `/api/v1/tool-calls/${encodeURIComponent(id)}`, decision)

export const disconnectBotTool = (bot: string, tool: string): Promise<void> => request('DELETE', botToolPath(bot, tool))

const botTurnsPath = (bot: string) => `/api/v1/workspaces/${encodeURIComponent(bot)}/turns`

export const fetchBotTurns = (bot: string) => itemsOf<BotTurn>(botTurnsPath(bot))

/** Takes an environment of a bot, which the caller has once the bot stopped, makes it last longer or gives it back. */
export const changeBotTurn = (bot: string, place: number, change: { do: 'take' | 'extend' | 'give'; note?: string }): Promise<BotTurn> =>
  request('POST', `${botTurnsPath(bot)}/${place}`, change)

export const fetchBotAsks = () => itemsOf<BotAsk>('/api/v1/bot-asks')

/** Says whether the caller did what a bot asked for. It also gives back what they have of the bot. */
export const answerBotAsk = (id: string, answer: { done: boolean; note?: string }): Promise<void> => request('POST', `/api/v1/bot-asks/${encodeURIComponent(id)}`, answer)
