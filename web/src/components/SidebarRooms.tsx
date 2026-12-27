import { useQuery } from '@tanstack/react-query'
import { Bot, Hash, Lock, UserRound } from 'lucide-react'
import { NavLink } from 'react-router-dom'

import { fetchDMs, fetchJoinedRooms, fetchUnread, type Room, type Unread } from '@/lib/api'
import { otherSide, pathOf, roomKeys, titleOf, unreadKey } from '@/lib/rooms'
import { cn } from '@/lib/utils'

/** The caller's rooms and direct messages, with what they have not read. */
export function SidebarRooms() {
  const rooms = useQuery({ queryKey: roomKeys.joined, queryFn: fetchJoinedRooms })
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs })
  const unread = useQuery({ queryKey: unreadKey, queryFn: fetchUnread })
  const pending = new Map(unread.data?.map((u) => [u.room_id, u]))

  return (
    <>
      <Section title="My rooms" rooms={rooms.data} pending={pending} />
      <Section title="Direct messages" rooms={dms.data} pending={pending} />
    </>
  )
}

function Section({ title, rooms, pending }: { title: string; rooms?: Room[]; pending: Map<string, Unread> }) {
  if (!rooms?.length) return null
  return (
    <nav aria-label={title} className="space-y-0.5 px-2 pt-4">
      <h2 className="px-3 pb-1 text-xs font-medium text-muted-foreground">{title}</h2>
      {rooms.map((room) => (
        <Entry key={room.id} room={room} unread={pending.get(room.id)} />
      ))}
    </nav>
  )
}

function RoomIcon({ room }: { room: Room }) {
  const look = { className: 'size-4 shrink-0', 'aria-hidden': true }
  if (room.kind === 'dm') return otherSide(room)?.kind === 'agent' ? <Bot {...look} /> : <UserRound {...look} />
  return room.visibility === 'private' ? <Lock {...look} /> : <Hash {...look} />
}

function Entry({ room, unread }: { room: Room; unread?: Unread }) {
  // In a direct message everything is meant for the caller.
  const count = room.kind === 'dm' ? unread?.messages : unread?.mentions
  return (
    <NavLink
      to={pathOf(room)}
      className={({ isActive }) =>
        cn(
          'flex items-center gap-2 rounded-md px-3 py-1.5 text-sm hover:bg-sidebar-accent',
          isActive && 'bg-sidebar-accent',
          unread && 'font-semibold',
        )
      }
    >
      <RoomIcon room={room} />
      <span className="truncate">{room.kind === 'dm' ? titleOf(room) : room.slug}</span>{' '}
      {unread && !count && <span className="sr-only">unread</span>}
      {!!count && (
        <span className="ml-auto shrink-0 rounded-full bg-primary px-1.5 text-xs font-medium text-primary-foreground">
          {count > 99 ? '99+' : count}{' '}
          <span className="sr-only">{room.kind === 'dm' ? 'unread' : 'mentions'}</span>
        </span>
      )}
    </NavLink>
  )
}
