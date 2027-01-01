import { ChevronLeft } from 'lucide-react'
import { useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { BackLink } from '@/components/BackLink'
import { useNarrow } from '@/lib/media'
import { cameFrom } from '@/lib/motion'
import { Permission } from '@/lib/permissions'

/** On a phone, the arrow of a page that opened over another. */
export function BackButton() {
  const { can } = useAuth()
  const { key } = useLocation()
  // Whoever may not read has nothing else.
  if (!useNarrow() || !can(Permission.RoomRead)) return null
  return (
    <BackLink
      to={cameFrom(key) ?? '/chats'}
      aria-label="Back"
      className="-ml-3 -mr-2 grid size-11 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-hover active:bg-selected"
    >
      <ChevronLeft className="size-6" aria-hidden />
    </BackLink>
  )
}
