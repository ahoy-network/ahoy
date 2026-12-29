import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import {
  accountKey,
  fetchAccount,
  fetchGlances,
  fetchServerMembers,
  glancesKey,
  type Server,
  type ServerGlance,
  type ServerMember, type ServerRole } from '@/lib/api'
import { useEveryone } from '@/lib/agents'
import { Permission } from '@/lib/permissions'

export const membersKey = ['server', 'members'] as const

export const ROLE: Record<ServerMember['role'], string> = {
  owner: 'Owner',
  admin: 'Admin',
  member: 'Member',
  observer: 'Observer',
  guest: 'Guest',
  '': 'No role',
}

// Notices only tell about the server of the page.
const LOOK_EVERY = 60_000

export interface Mine extends Server {
  current: boolean
  pending: number
  /** The address of its logo, when it has one. */
  logo?: string
}

/** The servers the caller is in, with what waits for them in each. */
export function useServers(): { servers: Mine[]; mayCreate: boolean } {
  const id = useAuth().me?.tenant.id
  const account = useQuery({ queryKey: accountKey, queryFn: fetchAccount })
  const teams = account.data?.teams ?? []
  const glances = useQuery({
    queryKey: glancesKey,
    queryFn: fetchGlances,
    enabled: teams.length > 1,
    refetchInterval: LOOK_EVERY,
    refetchOnWindowFocus: true,
  })
  const seen = new Map<string, ServerGlance>(glances.data?.map((g) => [g.id, g]))
  return {
    mayCreate: account.data?.may_create ?? false,
    servers: teams.map((t) => {
      const { pending = 0, logo } = seen.get(t.id) ?? {}
      return {
        ...t,
        current: t.id === id,
        pending,
        logo: logo && `/api/v1/s/${t.slug}/pictures/team/${t.id}?v=${logo}`,
      }
    }),
  }
}

export interface Colleague extends ServerMember {
  handle?: string
  title?: string
}

/** Everyone in the server with their role, called as the directory does, in order of name. */
export function useMembers(enabled = true) {
  const reads = useAuth().can(Permission.TeamRead)
  const members = useQuery({ queryKey: membersKey, queryFn: fetchServerMembers, enabled: enabled && reads })
  const people = new Map(useEveryone(enabled && reads).data?.map((p) => [p.id, p]))
  const data = members.data
    ?.map((m): Colleague => {
      const p = people.get(m.user_id)
      return { ...m, name: p?.name || m.name || m.email || p?.handle || 'Unknown', handle: p?.handle, title: p?.title }
    })
    .sort((a, b) => a.name.localeCompare(b.name))
  return { data, error: members.error, isPending: members.isPending, refetch: members.refetch }
}

/** The roles an administrator gives, and what each may do. */
export const SERVER_ROLES: { value: ServerRole; label: string; hint: string }[] = [
  { value: 'member', label: ROLE.member, hint: 'Uses the server, with their agents' },
  { value: 'admin', label: ROLE.admin, hint: 'Also changes its settings, members and invitations' },
  { value: 'guest', label: ROLE.guest, hint: 'Only sees the channels they are in' },
]
/** The ones an invitation to the server gives: a guest is invited to a channel. */
export const INVITED_ROLES = SERVER_ROLES.filter((r) => r.value !== 'guest')
