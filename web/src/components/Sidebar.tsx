import { useQuery } from '@tanstack/react-query'
import { Anchor, Hand, LogOut, Moon, Plus, Search, Settings, Sun, UsersRound } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link, NavLink } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { fetchDMs, fetchJoinedRooms, fetchUnread, type Room, type Unread } from '@/lib/api'
import { firstName, presenceOf, useTeamAgents, type Presence } from '@/lib/agents'
import { usePalette } from '@/lib/palette'
import { Permission } from '@/lib/permissions'
import { nameOf, othersIn, ownAgentIn, ownerOf, pathOf, roomKeys, titleOf, unreadKey } from '@/lib/rooms'
import { currentTheme, toggleTheme } from '@/lib/theme'
import { cn } from '@/lib/utils'
import { useWaitingCount } from '@/lib/waiting'

const row = (active: boolean, extra?: string | false) =>
  cn(
    'flex h-[34px] w-full items-center gap-2.5 rounded-md px-2 text-muted-foreground transition-colors hover:bg-hover hover:text-foreground max-md:h-11 max-md:text-base',
    active && 'bg-selected text-foreground',
    extra,
  )

/** Everything the caller has in the team, each in one place. On a phone it is a page of its own: `full`. */
export function Sidebar({ full = false }: { full?: boolean }) {
  const { me, can, logout } = useAuth()
  const reads = can(Permission.RoomRead)
  const agents = useTeamAgents(reads)
  const rooms = useQuery({ queryKey: roomKeys.joined, queryFn: fetchJoinedRooms, enabled: reads })
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs, enabled: reads })
  const unread = useQuery({ queryKey: unreadKey, queryFn: fetchUnread, enabled: reads })
  const pending = new Map(unread.data?.map((u) => [u.room_id, u]))
  const user = me?.user.id ?? ''

  const mine = agents.data?.filter((a) => a.mine) ?? []
  const withAgent = new Map<string, Room>()
  const direct: Room[] = []
  for (const dm of dms.data ?? []) {
    const own = ownAgentIn(dm, user)
    if (own?.workspace_id) withAgent.set(own.workspace_id, dm)
    else direct.push(dm)
  }
  const online = agents.data?.filter((a) => a.session?.online).length ?? 0
  const search = usePalette()

  return (
    <aside
      className={cn(
        'flex shrink-0 flex-col bg-sidebar [--ring:var(--bg-side)]',
        full ? 'min-h-0 w-full flex-1' : 'w-[272px] border-r',
      )}
    >
      <div className="flex items-center gap-2.5 px-3.5 pt-3.5 pb-2.5">
        <span className="grid size-[30px] place-items-center rounded-[9px] bg-primary text-primary-foreground">
          <Anchor className="size-4" aria-hidden />
        </span>
        <b className="min-w-0 flex-1 truncate text-base font-semibold">{me?.tenant.name || 'Ahoy'}</b>
        <ThemeButton />
      </div>
      {reads && (
        <div className="px-2.5 pb-2">
          <button
            type="button"
            className="flex h-9 w-full items-center gap-2 rounded-md bg-hover px-2.5 text-sm text-faint hover:text-muted-foreground"
            onClick={search}
          >
            <Search className="size-4" aria-hidden />
            Go to…
            <kbd className="ml-auto rounded border bg-raised px-1.5 font-sans text-[11px] max-md:hidden" aria-label="Command K">
              ⌘K
            </kbd>
          </button>
        </div>
      )}
      <nav aria-label="Main" className="min-h-0 flex-1 overflow-y-auto px-2 pt-0.5 pb-3">
        {reads && <Waiting />}
        {reads && (
          <NavLink to="/team" className={({ isActive }) => row(isActive)}>
            <span className="grid w-6 place-items-center">
              <UsersRound className="size-[18px]" aria-hidden />
            </span>
            <span className="truncate">Team</span>
            {online > 0 && <span className="ml-auto text-xs text-faint">{online} online</span>}
          </NavLink>
        )}
        {can(Permission.WorkspaceRead) && (
          <Section title="Your agents" add={can(Permission.WorkspaceWrite) ? { to: '/agents/new', label: 'New agent' } : undefined}>
            {mine.map((a) => (
              <Entry
                key={a.id}
                to={`/agents/${a.id}`}
                lead={<Avatar user={a.owner_id} name={a.name || a.handle} kind="agent" size={24} presence={presenceOf(a)} />}
                label={a.name || a.handle}
                unread={withAgent.get(a.id) && pending.get(withAgent.get(a.id)!.id)}
                doing={presenceOf(a)}
                direct
              />
            ))}
          </Section>
        )}
        {reads && (
          <Section title="Rooms" add={{ to: '/rooms', label: 'Find or create a room' }}>
            {rooms.data?.map((r) => (
              <Entry
                key={r.id}
                to={pathOf(r)}
                lead={<span aria-hidden className="w-6 text-center text-lg font-medium text-faint">#</span>}
                label={r.slug}
                unread={pending.get(r.id)}
              />
            ))}
          </Section>
        )}
        {reads && (
          <Section title="Direct messages" add={can(Permission.MessageSend) ? { onClick: search, label: 'New direct message' } : undefined}>
            {direct.map((dm) => (
              <DirectEntry key={dm.id} dm={dm} unread={pending.get(dm.id)} />
            ))}
          </Section>
        )}
      </nav>
      <div className="flex items-center gap-2.5 border-t px-3.5 py-2.5">
        <Avatar user={user} name={me?.user.name || me?.user.email || '?'} size={30} />
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{me?.user.name || me?.user.email}</span>
        <Link
          to="/me"
          aria-label="Settings"
          title="Settings"
          className="grid size-[34px] place-items-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
        >
          <Settings className="size-[18px]" aria-hidden />
        </Link>
        <button
          type="button"
          aria-label="Sign out"
          title="Sign out"
          className="grid size-[34px] place-items-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
          onClick={() => void logout()}
        >
          <LogOut className="size-[18px]" aria-hidden />
        </button>
      </div>
    </aside>
  )
}

function ThemeButton() {
  const [theme, setTheme] = useState(currentTheme)
  const Icon = theme === 'dark' ? Sun : Moon
  return (
    <button
      type="button"
      aria-label={theme === 'dark' ? 'Use the light theme' : 'Use the dark theme'}
      title="Theme"
      className="grid size-[34px] place-items-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
      onClick={() => setTheme(toggleTheme())}
    >
      <Icon className="size-[18px]" aria-hidden />
    </button>
  )
}

/** What waits for the caller's decision; only there when something does. */
function Waiting() {
  const count = useWaitingCount()
  if (!count) return null
  return (
    <NavLink
      to="/waiting"
      className={({ isActive }) =>
        row(isActive, cn('font-semibold text-attention hover:text-attention', isActive && 'bg-attention-soft'))
      }
    >
      <span className="grid w-6 place-items-center">
        <Hand className="size-[18px]" aria-hidden />
      </span>
      <span className="truncate">Waiting for you</span>{' '}
      <span className="ml-auto grid h-5 min-w-5 place-items-center rounded-full bg-attention-dot px-1.5 text-xs font-semibold text-[oklch(.25_.05_60)] tabular-nums">
        {count > 99 ? '99+' : count}
      </span>
    </NavLink>
  )
}

type Add = { label: string } & ({ to: string } | { onClick: () => void })

function Section({ title, add, children }: { title: string; add?: Add; children: ReactNode }) {
  const plus = 'grid size-[22px] place-items-center rounded-md hover:bg-hover hover:text-foreground'
  return (
    <section aria-label={title}>
      <h2 className="mx-2 mt-[18px] mb-1 flex items-center justify-between text-xs font-semibold tracking-[.04em] text-faint uppercase">
        {title}
        {add &&
          ('to' in add ? (
            <Link to={add.to} aria-label={add.label} title={add.label} className={plus}>
              <Plus className="size-4" aria-hidden />
            </Link>
          ) : (
            <button type="button" aria-label={add.label} title={add.label} className={plus} onClick={add.onClick}>
              <Plus className="size-4" aria-hidden />
            </button>
          ))}
      </h2>
      {children}
    </section>
  )
}

interface EntryProps {
  to: string
  lead: ReactNode
  label: ReactNode
  unread?: Unread
  /** Everything said there is meant for the caller, so every message counts. */
  direct?: boolean
  /** What an agent of the caller is doing. */
  doing?: Presence
}

function Entry({ to, lead, label, unread, direct, doing }: EntryProps) {
  const count = direct ? unread?.messages : unread?.mentions
  return (
    <NavLink to={to} className={({ isActive }) => row(isActive, unread && 'font-semibold text-foreground')}>
      {lead}
      <span className="min-w-0 truncate">{label}</span>{' '}
      {doing === 'waiting' && <span className="ml-auto shrink-0 text-xs font-semibold text-attention">needs you</span>}
      {doing === 'working' && <span className="ml-auto shrink-0 text-xs font-normal text-faint">working</span>}{' '}
      {unread && !count && <span className="sr-only">unread</span>}
      {!!count && (
        <span
          className={cn(
            'grid h-5 min-w-5 shrink-0 place-items-center rounded-full bg-primary px-1.5 text-xs font-semibold text-primary-foreground tabular-nums',
            doing !== 'waiting' && doing !== 'working' && 'ml-auto',
          )}
        >
          {count > 99 ? '99+' : count}{' '}
          <span className="sr-only">{direct ? 'unread' : 'mentions'}</span>
        </span>
      )}
    </NavLink>
  )
}

/** A person, someone's agent as "backend · Ana", or several. */
function DirectEntry({ dm, unread }: { dm: Room; unread?: Unread }) {
  const others = othersIn(dm)
  const [first] = others
  const lead = first ? (
    <Avatar user={first.user_id} name={nameOf(first)} kind={first.kind} size={24} />
  ) : (
    <Avatar user="" name="?" size={24} />
  )
  const owner = others.length === 1 && first?.kind === 'agent' ? ownerOf(dm, first) : undefined
  const label = owner ? (
    <>
      {nameOf(first)} <span className="font-normal text-faint">· {firstName(nameOf(owner))}</span>
    </>
  ) : (
    titleOf(dm)
  )
  return <Entry to={pathOf(dm)} lead={lead} label={label} unread={unread} direct />
}
