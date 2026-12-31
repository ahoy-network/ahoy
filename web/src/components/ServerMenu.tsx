import { ChevronDown, LogOut, Plus, Settings, UserPlus } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ServerLogo } from '@/components/Avatar'
import { InviteDialog } from '@/components/InviteDialog'
import { LeaveDialog, OtherServerDialog } from '@/components/ServerDialogs'
import { useInviting, useReceived } from '@/lib/invitations'
import { Permission } from '@/lib/permissions'
import { serverPath } from '@/lib/server'
import { ROLE, useMembers, useServers } from '@/lib/servers'

const item =
  'flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] hover:bg-hover focus-visible:bg-hover focus-visible:outline-none finger:h-12 finger:gap-3 finger:text-base'

type Asking = 'other' | 'invite' | 'leave'

/** The name of the server, which opens what one does with it and the way to the others. */
export function ServerMenu() {
  const { me } = useAuth()
  const [open, setOpen] = useState(false)
  const [asking, setAsking] = useState<Asking>()
  const invited = useReceived().data?.length ?? 0
  const box = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const name = me?.tenant.name || 'Ahoy'

  useEffect(() => {
    if (!open) return
    const outside = (e: PointerEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false)
    }
    window.addEventListener('pointerdown', outside)
    return () => window.removeEventListener('pointerdown', outside)
  }, [open])

  return (
    <div
      ref={box}
      className="relative min-w-0 flex-1"
      onKeyDown={(e) => {
        if (e.key !== 'Escape' || !open) return
        setOpen(false)
        button.current?.focus()
      }}
    >
      <button
        ref={button}
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        className="flex h-8 max-w-full items-center gap-2 rounded-md px-1.5 hover:bg-hover aria-expanded:bg-hover finger:h-11 finger:gap-2.5 finger:[--face:1.5]"
        onClick={() => setOpen(!open)}
      >
        <ServerLogo id={me?.tenant.id} name={name} />
        <b className="min-w-0 truncate font-semibold finger:text-lg finger:font-bold">{name}</b>
        <ChevronDown className="size-3.5 shrink-0 text-faint" aria-hidden />
        {invited > 0 && (
          <>
            <i aria-hidden className="size-2 shrink-0 rounded-full bg-unread" />
            <span className="sr-only">, you have an invitation</span>
          </>
        )}
      </button>
      {open && (
        <Menu
          invited={invited}
          onClose={() => setOpen(false)}
          onAsk={(what) => {
            setOpen(false)
            setAsking(what)
          }}
        />
      )}
      {asking === 'other' && <OtherServerDialog onClose={() => setAsking(undefined)} />}
      {asking === 'invite' && <InviteDialog onClose={() => setAsking(undefined)} />}
      {asking === 'leave' && <LeaveDialog onClose={() => setAsking(undefined)} />}
    </div>
  )
}

function Menu({ invited, onClose, onAsk }: { invited: number; onClose: () => void; onAsk: (what: Asking) => void }) {
  const { me, can } = useAuth()
  const navigate = useNavigate()
  const { servers } = useServers()
  const { may } = useInviting()
  const members = useMembers().data
  const list = useRef<HTMLDivElement>(null)
  const others = servers.filter((s) => !s.current)
  const own = members?.find((m) => m.user_id === me?.user.id)

  useEffect(() => list.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus(), [])

  const step = (by: number) => {
    const all = [...(list.current?.querySelectorAll<HTMLElement>('[role=menuitem]') ?? [])]
    const at = all.indexOf(document.activeElement as HTMLElement)
    all[(at + by + all.length) % all.length]?.focus()
  }

  return (
    <div
      ref={list}
      role="menu"
      aria-label="Server"
      className="absolute top-9 left-0 z-30 w-64 rounded-lg bg-raised p-1 shadow-overlay finger:top-11 finger:w-72"
      onKeyDown={(e) => {
        if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
        e.preventDefault()
        step(e.key === 'ArrowDown' ? 1 : -1)
      }}
    >
      <div className="px-2 py-1.5 text-xs text-faint">
        <p className="truncate">
          {window.location.host}
          {serverPath('/', me?.tenant.slug)}
        </p>
        <p>
          {!can(Permission.TeamRead) ? ROLE.guest : members ? (members.length === 1 ? '1 person' : `${members.length} people`) : '…'}
          {own && ` · ${ROLE[own.role]}`}
        </p>
      </div>
      {may && (
        <Item icon={<UserPlus className="size-[15px]" aria-hidden />} onClick={() => onAsk('invite')}>
          Invite people…
        </Item>
      )}
      {can(Permission.AdminAccess) && (
        <Item
          icon={<Settings className="size-[15px]" aria-hidden />}
          onClick={() => {
            onClose()
            navigate('/admin')
          }}
        >
          Server settings
        </Item>
      )}
      <Item icon={<LogOut className="size-[15px]" aria-hidden />} onClick={() => onAsk('leave')}>
        Leave the server…
      </Item>
      <hr className="-mx-1 my-1" />
      {others.map((s) => (
        <a key={s.id} role="menuitem" href={serverPath('/', s.slug)} className={item}>
          <ServerLogo id={s.id} name={s.name} src={s.logo} />
          <span className="min-w-0 truncate">{s.name}</span>{' '}
          {s.pending > 0 && (
            <>
              <span className="ml-auto text-xs font-semibold tabular-nums">{s.pending > 99 ? '99+' : s.pending}</span>{' '}
              <span className="sr-only">waiting for you</span>
            </>
          )}
        </a>
      ))}
      <Item icon={<Plus className="size-[15px]" aria-hidden />} onClick={() => onAsk('other')}>
        Create or join a server…
        {invited > 0 && <span className="ml-auto text-xs font-semibold text-link">Invited</span>}
      </Item>
    </div>
  )
}

function Item({ icon, onClick, children }: { icon: ReactNode; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" role="menuitem" className={item} onClick={onClick}>
      <span className="grid w-5 shrink-0 place-items-center text-faint">{icon}</span>
      {children}
    </button>
  )
}
