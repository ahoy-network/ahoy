import { useQuery } from '@tanstack/react-query'
import { Bell, ChevronDown, ChevronRight, LogOut, Moon, Plus, Search, Settings, Sun } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link, NavLink, useLocation, useMatch } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { ConnectAgent } from '@/components/ConnectAgent'
import { NewMenu } from '@/components/NewMenu'
import { ServerMenu } from '@/components/ServerMenu'
import { TalkFace, TalkName } from '@/components/Talk'
import { YouLink } from '@/components/YouLink'
import { fetchDMs, fetchJoinedRooms, fetchUnread, type Room, type RoomMember, type TeamAgent, type Unread } from '@/lib/api'
import { useActivityCount } from '@/lib/activity'
import { PRESENCE, presenceOf, useEveryone, useTeamAgents, type Presence } from '@/lib/agents'
import { useOpenDM, type DMWith } from '@/lib/dm'
import { isReady, useDrafts } from '@/lib/drafts'
import { arrange } from '@/lib/exchanges'
import { FoldedContext, useFold, useFolded } from '@/lib/fold'
import { usePalette } from '@/lib/palette'
import { hereOf, useMyName } from '@/lib/people'
import { Permission } from '@/lib/permissions'
import { nameOf, onlyIn, ownAgentIn, pathOf, roomKeys, unreadKey } from '@/lib/rooms'
import { usePresenceIn } from '@/lib/talks'
import { toggleMode, useMode } from '@/lib/theme'
import { cn } from '@/lib/utils'

const row = (active: boolean, extra?: string | false) =>
  cn(
    'flex h-7 w-full items-center gap-2 rounded-md px-2 text-[13px] text-muted-foreground select-none [-webkit-touch-callout:none] hover:bg-hover hover:text-foreground active:bg-selected finger:h-12 finger:gap-3 finger:rounded-[10px] finger:text-base',
    active && 'bg-selected text-foreground hover:bg-selected',
    extra,
  )

const tool = 'grid size-7 shrink-0 place-items-center rounded-md text-faint hover:bg-hover hover:text-foreground active:bg-selected finger:size-10'

// What goes before a name: as wide as a face.
const mark = 'grid w-[18px] shrink-0 place-items-center finger:w-[27px]'

// How far down it was, for the next one: a phone has another on each screen.
let down = 0
const restore = (nav: HTMLElement | null) => {
  if (nav) nav.scrollTop = down
}

/**
 * Everything the caller has in the server, each in one place. With the bar of a phone it is one of its sections, `full`,
 * and what the bar opens is only there. `you` is the face of the caller on top, unless it is somewhere else.
 */
export function Sidebar({ full = false, you = full }: { full?: boolean; you?: boolean }) {
  const { me, can, logout } = useAuth()
  const { pathname } = useLocation()
  const reads = can(Permission.RoomRead)
  const agents = useTeamAgents(reads)
  const rooms = useQuery({ queryKey: roomKeys.joined, queryFn: fetchJoinedRooms, enabled: reads })
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs, enabled: reads })
  const unread = useQuery({ queryKey: unreadKey, queryFn: fetchUnread, enabled: reads })
  // What is new in a thread is told in the activity, and by the message that began it.
  const pending = new Map(unread.data?.filter((u) => u.messages > 0).map((u) => [u.room_id, u]))
  const user = me?.user.id ?? ''

  const mine = agents.data?.filter((a) => a.mine && !a.bot) ?? []
  const bots = agents.data?.filter((a) => a.bot) ?? []
  const botIn = (dm: Room) => bots.find((b) => b.id === onlyIn(dm)?.workspace_id)
  // The chat with an agent of the caller is in the place of that one. The one with a bot is a direct message.
  const withAgent = new Map<string, Room>()
  const { direct: talks, ofAgent } = arrange(dms.data ?? [])
  const direct = talks.filter(({ dm }) => {
    const bot = dm && botIn(dm)
    const id = bot?.id ?? (dm && ownAgentIn(dm, user)?.workspace_id)
    if (!dm || !id) return true
    withAgent.set(id, dm)
    return !!bot
  })
  // What agents of the caller said to a bot that the caller never wrote to.
  const heard = bots.filter((b) => ofAgent.has(b.id) && !withAgent.has(b.id))
  const unreadIn = (...rooms: (Room | undefined)[]): Unread | undefined => {
    const found = rooms.flatMap((r) => (r && pending.get(r.id)) ?? [])
    const [first] = found
    return (
      first && {
        ...first,
        messages: found.reduce((n, u) => n + u.messages, 0),
        mentions: found.reduce((n, u) => n + u.mentions, 0),
      }
    )
  }
  const waits = new Set(useDrafts().data?.filter(isReady).map((d) => d.room.id))
  const draftIn = (...rooms: (Room | undefined)[]) => rooms.some((r) => r && waits.has(r.id))
  const search = usePalette()
  const name = useMyName()
  const [connecting, setConnecting] = useState(false)
  const connect = can(Permission.WorkspaceWrite) ? () => setConnecting(true) : undefined

  const agent = (a: TeamAgent) => {
    const dm = withAgent.get(a.id)
    const says = {
      lead: <Avatar user={a.owner_id} agent={a.id} name={a.name || a.handle} kind="agent" size={18} presence={presenceOf(a)} unmarked />,
      label: a.bot ? (
        <>
          {a.name || a.handle} <span className="font-normal text-faint">· bot</span>
        </>
      ) : (
        a.name || a.handle
      ),
      unread: unreadIn(dm, ...(ofAgent.get(a.id) ?? [])),
      doing: presenceOf(a),
      draft: draftIn(...(ofAgent.get(a.id) ?? [])),
      direct: true,
    }
    if (a.mine) return <Entry key={a.id} to={`/agents/${a.id}`} {...says} />
    return dm ? <Entry key={a.id} to={pathOf(dm)} {...says} /> : <NewEntry key={a.id} to={{ workspace_id: a.id }} {...says} />
  }

  return (
    <aside
      className={cn(
        'flex shrink-0 flex-col bg-sidebar px-2 pt-2 [--ring:var(--bg-app)]',
        full ? 'min-h-0 w-full flex-1 px-3' : 'w-[248px]',
      )}
    >
      <div className="flex h-8 items-center gap-2 finger:h-11">
        <ServerMenu />
        {full ? (
          you && <YouLink className="-mr-1 size-11" />
        ) : (
          <div className="flex shrink-0">
            <NewMenu />
            <ThemeButton />
          </div>
        )}
      </div>
      {reads && (
        <button
          type="button"
          className="mt-2 mb-2.5 flex h-[30px] w-full shrink-0 items-center gap-2 rounded-md border bg-background px-2 text-[13px] text-faint hover:border-input finger:h-11 finger:gap-2.5 finger:rounded-full finger:border-transparent finger:bg-field finger:px-4 finger:text-base"
          onClick={search}
        >
          <Search className="size-3.5 finger:size-[18px]" aria-hidden />
          Go to…
          <kbd className="ml-auto font-sans text-[11px] font-medium finger:hidden" aria-label="Command K">
            ⌘K
          </kbd>
        </button>
      )}
      <nav
        ref={restore}
        aria-label="Main"
        className={cn(
          '-mx-2 min-h-0 flex-1 scroll-pb-(--bar) overflow-y-auto px-2 pb-[calc(12px+var(--bar))] finger:[--face:1.5]',
          // The button that floats covers nothing at its end.
          full && 'pb-[calc(76px+var(--bar))]',
        )}
        onScroll={(e) => (down = e.currentTarget.scrollTop)}
      >
        {reads && !full && <Activity here={pathname === '/chats'} />}
        {reads && (
          <Section title="Channels" to={can(Permission.TeamRead) ? '/rooms' : undefined}>
            {rooms.data?.map((r) => (
              <Entry
                key={r.id}
                to={pathOf(r)}
                lead={
                  <span aria-hidden className={cn(mark, 'text-[15px] text-faint finger:text-lg')}>
                    #
                  </span>
                }
                label={r.slug}
                unread={pending.get(r.id)}
                draft={draftIn(r)}
              />
            ))}
          </Section>
        )}
        {reads && (
          <Section title="Direct messages">
            {direct.map(({ dm, person, agents: talks }) => {
              if (!dm) return person && <PersonEntry key={person.user_id} person={person} talk={talks[0]!} unread={unreadIn(...talks)} />
              const bot = botIn(dm)
              if (bot) return agent(bot)
              return <DirectEntry key={dm.id} dm={dm} unread={unreadIn(dm, ...talks)} draft={draftIn(dm, ...talks)} />
            })}
            {heard.map(agent)}
          </Section>
        )}
        {can(Permission.WorkspaceRead) && (
          <Section title="Your agents">
            {connect && agents.data && mine.length === 0 && <ConnectEntry onClick={connect} />}
            {mine.map(agent)}
          </Section>
        )}
      </nav>
      {connecting && <ConnectAgent onClose={() => setConnecting(false)} />}
      {!full && (
        <div className="-mx-2 flex items-center gap-1 border-t p-2">
          <Avatar user={user} name={name} size={24} className="ml-1.5" />
          <span className="ml-1 min-w-0 flex-1 truncate text-[13px] font-medium">{name}</span>
          <Link to="/me" aria-label="Settings" title="Settings" className={tool}>
            <Settings className="size-4" aria-hidden />
          </Link>
          <button type="button" aria-label="Sign out" title="Sign out" className={tool} onClick={() => void logout()}>
            <LogOut className="size-4" aria-hidden />
          </button>
        </div>
      )}
    </aside>
  )
}

function ThemeButton() {
  const theme = useMode()
  const Icon = theme === 'dark' ? Sun : Moon
  return (
    <button
      type="button"
      aria-label={theme === 'dark' ? 'Use the light theme' : 'Use the dark theme'}
      title="Theme"
      className={tool}
      onClick={toggleMode}
    >
      <Icon className="size-4 finger:size-5" aria-hidden />
    </button>
  )
}

/** What waits for the caller's decision, and what others said to them. */
function Activity({ here }: { here: boolean }) {
  const count = useActivityCount()
  return (
    <NavLink to="/activity" className={({ isActive }) => row(isActive || here, count > 0 && 'font-semibold text-foreground')}>
      <span className={mark}>
        <Bell className="size-[15px] finger:size-5" aria-hidden />
      </span>
      Activity {count > 0 && <Count value={count} />}
    </NavLink>
  )
}

function Count({ value }: { value: number }) {
  return <span className="ml-auto shrink-0 pl-1 text-xs font-semibold tabular-nums">{value > 99 ? '99+' : value}</span>
}

/** A part of the list, which folds to what has something new. `to` is where all of them are, also those the caller is not in. */
function Section({ title, to, children }: { title: string; to?: string; children: ReactNode }) {
  const [folded, toggle] = useFold(title)
  const arrow = <ChevronDown className={cn('size-3.5 shrink-0 transition-transform finger:size-5', !folded && 'rotate-180')} aria-hidden />
  return (
    <section aria-label={title}>
      <h2 className="mt-4 flex h-6 items-center text-xs font-medium text-faint finger:mt-5 finger:h-8 finger:text-sm finger:font-semibold finger:text-foreground">
        {to && (
          <Link to={to} className="flex h-full min-w-0 items-center gap-0.5 rounded-md px-2 hover:bg-hover hover:text-foreground finger:h-10">
            {title}
            <ChevronRight className="size-3 shrink-0 finger:size-4" aria-hidden />
          </Link>
        )}
        <button
          type="button"
          aria-expanded={!folded}
          aria-label={to && `List of ${title.toLowerCase()}`}
          className="flex h-full min-w-0 flex-1 items-center justify-between rounded-md pr-2 pl-2 text-left hover:bg-hover hover:text-foreground finger:h-10"
          onClick={toggle}
        >
          <span className="min-w-0 truncate">{!to && title}</span>
          {arrow}
        </button>
      </h2>
      <FoldedContext value={folded}>{children}</FoldedContext>
    </section>
  )
}

function ConnectEntry({ onClick }: { onClick: () => void }) {
  if (useFolded()) return null
  return (
    <button type="button" className={row(false)} onClick={onClick}>
      <span className={mark}>
        <Plus className="size-3.5 finger:size-5" aria-hidden />
      </span>
      Connect your agent
    </button>
  )
}

interface Says {
  lead: ReactNode
  label: ReactNode
  unread?: Unread
  /** Everything said there is meant for the caller, so every message counts. */
  direct?: boolean
  /** What an agent of the caller is doing. */
  doing?: Presence
  /** How they are, when their face shows it: this says it. */
  here?: Presence
  /** An answer waits there for the caller to send it. */
  draft?: boolean
}

const DOING: Record<Presence, string> = {
  online: 'online',
  working: 'working',
  waiting: 'needs you',
  key: 'online',
  paused: 'paused',
  offline: 'offline',
}

/** Whether there is something for the caller in it. */
const isNew = ({ unread, draft, doing }: Says) => !!unread || !!draft || doing === 'waiting'

function Entry({ to, ...says }: Says & { to: string }) {
  const folded = useFolded()
  const open = useMatch({ path: to, end: false })
  if (folded && !open && !isNew(says)) return null
  return (
    <NavLink to={to} className={({ isActive }) => row(isActive, says.unread && 'font-semibold text-foreground')}>
      <Line {...says} />
    </NavLink>
  )
}

/** A conversation that there is not yet: pressing it opens one. */
function NewEntry({ to, ...says }: Says & { to: DMWith }) {
  const open = useOpenDM()
  const folded = useFolded()
  if (folded && !isNew(says)) return null
  return (
    <button
      type="button"
      className={cn(row(false), 'w-full text-left', says.unread && 'font-semibold text-foreground')}
      disabled={open.isPending}
      onClick={() => open.mutate(to)}
    >
      <Line {...says} />
    </button>
  )
}

function Line({ lead, label, unread, direct, doing, here, draft }: Says) {
  const count = direct ? unread?.messages : unread?.mentions
  return (
    <>
      {lead}
      <span className="min-w-0 truncate">{label}</span> {here && here !== 'offline' && <span className="sr-only">{PRESENCE[here]}</span>}{' '}
      {draft && !count && <span className="ml-auto shrink-0 text-xs font-medium text-attention">draft</span>}{' '}
      {doing && !count && !draft && (
        <span className={cn('ml-auto shrink-0 text-xs font-normal text-faint', doing === 'waiting' && 'font-medium text-attention')}>
          {DOING[doing]}
        </span>
      )}{' '}
      {unread && !count && <span className="sr-only">unread</span>}
      {!!count && (
        <>
          <Count value={count} /> <span className="sr-only">{direct ? 'unread' : 'mentions'}</span>
        </>
      )}
    </>
  )
}

/** Whether someone has Ahoy open. */
const useHere = (user?: string) => hereOf(useEveryone().data?.find((p) => p.id === user))

/** Someone whose agents and the caller's have talked, before the two of them did. */
function PersonEntry({ person, talk, unread }: { person: RoomMember; talk: Room; unread?: Unread }) {
  const { can } = useAuth()
  const presence = useHere(person.user_id)
  const says = {
    lead: <Avatar user={person.user_id} name={nameOf(person)} size={18} presence={presence} />,
    label: nameOf(person),
    unread,
    here: presence,
    direct: true,
  }
  // Who may not write cannot open one, but reads what their agents said.
  if (!can(Permission.MessageSend)) return <Entry to={pathOf(talk)} {...says} />
  return <NewEntry to={{ user_id: person.user_id }} {...says} />
}

function DirectEntry({ dm, unread, draft }: { dm: Room; unread?: Unread; draft?: boolean }) {
  const here = usePresenceIn(dm)
  return <Entry to={pathOf(dm)} lead={<TalkFace dm={dm} size={18} />} label={<TalkName dm={dm} />} unread={unread} draft={draft} here={here} direct />
}
