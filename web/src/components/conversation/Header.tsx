import { ChevronLeft } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useLocation } from 'react-router-dom'

import { AgentBadge, Avatar } from '@/components/Avatar'
import { BackLink } from '@/components/BackLink'
import type { Room, TeamAgent, Workspace } from '@/lib/api'
import { agentStatus, presenceOf, type Status } from '@/lib/agents'
import { useNarrow } from '@/lib/media'
import { topUnder } from '@/lib/motion'
import { headcount } from '@/lib/rooms'
import { cn } from '@/lib/utils'

interface Props {
  lead?: ReactNode
  title: ReactNode
  badge?: ReactNode
  status?: Status
  /** The views of the conversation, under its name. */
  tabs?: ReactNode
  /** Where pressing its name goes. It is for a finger or a mouse: a button on the right goes there too. */
  opens?: string
  /** What goes on the right. */
  children?: ReactNode
}

/** The top of a conversation and of its other views: who or what it is, and how it is now. */
export function Header({ lead, title, badge, status, tabs, opens, children }: Props) {
  const narrow = useNarrow()
  const back = topUnder(useLocation().key) ?? '/chats'
  return (
    <header className="shrink-0 border-b short:flex short:h-11 short:items-center short:gap-2.5 short:px-2 in-data-tight:hidden!">
      <div className={cn('flex h-12 items-center gap-2.5 px-2 finger:h-14 short:contents', !narrow && 'pl-5')}>
        {narrow && (
          <BackLink
            to={back}
            far
            aria-label={back === '/chats' ? 'Back to home' : back.startsWith('/messages') ? 'Back to messages' : back.startsWith('/activity') ? 'Back to activity' : 'Back'}
            className="-mr-1 grid size-11 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-hover active:bg-selected"
          >
            <ChevronLeft className="size-6" aria-hidden />
          </BackLink>
        )}
        <div className="relative flex min-w-0 flex-1 items-center gap-2.5">
        {lead}
        {/* With a finger, how it is goes under its name: beside it there is no place for both. */}
        <div className="flex min-w-0 flex-1 items-baseline gap-2.5 finger:flex-col finger:items-stretch finger:gap-0 finger:leading-tight short:flex-row short:items-baseline short:gap-2.5">
          <div className="contents finger:flex finger:min-w-0 finger:items-baseline finger:gap-1.5">
            <h1 className="truncate font-semibold finger:text-base">{title}</h1>
            {badge}
          </div>
          {status && (
            <p
              className={cn(
                'min-w-0 flex-1 truncate text-[13px] text-muted-foreground finger:flex-none finger:text-xs short:flex-1',
                status.tone === 'attention' && 'text-attention',
              )}
            >
              {status.text}
            </p>
          )}
        </div>
        {opens && <Link to={opens} aria-hidden tabIndex={-1} className="absolute inset-0" />}
        </div>
        <div className="contents short:order-2 short:flex">{children}</div>
      </div>
      {tabs && <div className="-mb-px px-5 short:order-1 short:mb-0 short:max-w-1/2 short:px-1">{tabs}</div>}
    </header>
  )
}

/** A room's address, with its topic and who is in it. */
export function RoomHeader({ room, tabs, opens, children }: { room: Room; tabs?: ReactNode; opens?: string; children?: ReactNode }) {
  const about = room.topic || (room.name.toLowerCase() === room.slug ? '' : room.name)
  return (
    <Header title={`#${room.slug}`} status={{ text: [about, headcount(room)].filter(Boolean).join(' · ') }} tabs={tabs} opens={opens}>
      {children}
    </Header>
  )
}

/** One of the caller's agents, and whether it is there. `agent` is absent while its presence is not known. */
export function OwnAgentHeader({ workspace, agent, tabs }: { workspace: Workspace; agent?: TeamAgent; tabs?: ReactNode }) {
  const name = workspace.name || workspace.handle
  return (
    <Header
      lead={<Avatar user={workspace.owner_id} agent={workspace.id} name={name} kind="agent" size={24} presence={agent && presenceOf(agent)} />}
      title={name}
      badge={<AgentBadge owner="you" mine bot={workspace.bot} />}
      status={agent && agentStatus(agent, 'you')}
      tabs={tabs}
    />
  )
}
