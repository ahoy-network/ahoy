import { Plus } from 'lucide-react'
import { useState } from 'react'

import { ServerLogo } from '@/components/Avatar'
import { OtherServerDialog } from '@/components/ServerDialogs'
import { useReceived } from '@/lib/invitations'
import { serverPath } from '@/lib/server'
import { useServers } from '@/lib/servers'
import { cn } from '@/lib/utils'

/** The servers of the caller, one click away. With a single one there is nothing to choose. */
export function ServerRail() {
  const { servers } = useServers()
  const invited = !!useReceived().data?.length
  const [asking, setAsking] = useState(false)
  if (servers.length < 2) return null
  return (
    <nav aria-label="Servers" className="hidden w-14 shrink-0 flex-col items-center gap-3 overflow-y-auto border-r bg-sidebar py-3.5 md:flex">
      {servers.map((s) => (
        <a
          key={s.id}
          href={serverPath('/', s.slug)}
          title={s.name}
          aria-label={s.pending && !s.current ? `${s.name}, something waits for you` : s.name}
          aria-current={s.current ? 'page' : undefined}
          className={cn(
            'relative rounded-[9px] p-0.5 outline-2 outline-offset-1 outline-transparent hover:outline-input focus-visible:outline-ring',
            s.current && 'outline-foreground hover:outline-foreground',
          )}
        >
          <ServerLogo id={s.id} name={s.name} src={s.logo} size={32} />
          {!s.current && s.pending > 0 && <Dot />}
        </a>
      ))}
      <button
        type="button"
        aria-label={invited ? 'Create or join a server, you have an invitation' : 'Create or join a server'}
        title="Create or join a server"
        className="relative grid size-9 shrink-0 place-items-center rounded-[9px] border border-dashed border-input text-faint hover:text-foreground"
        onClick={() => setAsking(true)}
      >
        <Plus className="size-4" aria-hidden />
        {invited && <Dot />}
      </button>
      {asking && <OtherServerDialog onClose={() => setAsking(false)} />}
    </nav>
  )
}

function Dot() {
  return <i aria-hidden className="absolute -top-0.5 -right-0.5 size-2.5 rounded-full bg-unread shadow-[0_0_0_2px_var(--bg-app)]" />
}
