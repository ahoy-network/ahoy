import { Link, useLocation } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { useMyName } from '@/lib/people'
import { cn } from '@/lib/utils'

/** The face of the caller, which opens what is theirs. */
export function YouLink({ className }: { className?: string }) {
  const { me } = useAuth()
  const { pathname } = useLocation()
  const name = useMyName()
  const on = ['/me', '/connections', '/inbox'].includes(pathname)
  return (
    <Link
      to="/me"
      replace={on}
      aria-label="You"
      aria-current={on ? 'page' : undefined}
      className={cn('grid shrink-0 place-items-center rounded-full transition-transform [-webkit-touch-callout:none] active:scale-95', className)}
    >
      <Avatar user={me?.user.id ?? ''} name={name} size={28} />
    </Link>
  )
}
