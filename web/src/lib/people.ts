import { useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { ago, type Presence } from '@/lib/agents'
import { ApiError, fetchMyPerson, type Person } from '@/lib/api'

export const myPersonKey = ['people', 'me'] as const

export const isMissing = (err: unknown) => err instanceof ApiError && err.status === 404

/** The caller's entry in the directory, created moments after their first sign-in. */
export function useMyPerson() {
  return useQuery({
    queryKey: myPersonKey,
    queryFn: fetchMyPerson,
    retry: (failures, err) => isMissing(err) && failures < 3,
    retryDelay: 500,
  })
}

/** What the caller is called: the name they chose, or the one they signed in with. */
export function useMyName(): string {
  const me = useAuth().me?.user
  return useMyPerson().data?.name || me?.name || me?.email || '?'
}

/** How the face of someone looks. */
export const hereOf = (person?: Person): Presence => (person?.online ? 'online' : 'offline')

/** The same, or nothing of whoever hides it: to call them offline would be to say what is not known. */
export const knownHere = (person?: Person): Presence | undefined => (person?.online || person?.seen_at ? hereOf(person) : undefined)

/** "Online", "Seen 3 hours ago", or nothing when it is not known. */
export const seenText = (person: Person): string =>
  person.online ? 'Online' : person.seen_at ? `Seen ${ago(person.seen_at)}` : ''

/** "3:40 p.m." in a time zone, or nothing when this browser does not know it. */
export function timeIn(zone: string, now = new Date()): string | undefined {
  if (!zone) return undefined
  try {
    return new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit', timeZone: zone }).format(now)
  } catch {
    return undefined
  }
}

/** Where someone is and what time it is there. */
export function whereabouts(person: Pick<Person, 'location' | 'timezone'>, now?: Date): string {
  const time = timeIn(person.timezone, now)
  return [person.location, time && `${time} local time`].filter(Boolean).join(' · ')
}
