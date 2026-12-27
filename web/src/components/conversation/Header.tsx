import type { ReactNode } from 'react'

import { AgentBadge, Avatar } from '@/components/Avatar'
import type { Room, TeamAgent, Workspace } from '@/lib/api'
import { agentStatus, presenceOf, type Status } from '@/lib/agents'
import { titleOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'

interface Props {
  lead?: ReactNode
  title: ReactNode
  badge?: ReactNode
  status?: Status
  /** What goes on the right: the views of the conversation. */
  children?: ReactNode
}

/** The top of a conversation and of its other views: who or what it is, and how it is now. */
export function Header({ lead, title, badge, status, children }: Props) {
  return (
    <header className="flex min-h-[60px] shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-b px-4 py-2 sm:px-6">
      {lead}
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-2">
          <h1 className="truncate text-base font-semibold">{title}</h1>
          {badge}
        </div>
        {status && (
          <p
            className={cn(
              'truncate text-[13px] text-muted-foreground',
              status.tone === 'online' && 'text-online',
              status.tone === 'attention' && 'text-attention',
            )}
          >
            {status.text}
          </p>
        )}
      </div>
      {children}
    </header>
  )
}

/** A room's name, with its address, topic and who is in it. */
export function RoomHeader({ room, children }: { room: Room; children?: ReactNode }) {
  const people = `${room.people} ${room.people === 1 ? 'person' : 'people'}`
  const agents = `${room.agents} ${room.agents === 1 ? 'agent' : 'agents'}`
  return (
    <Header title={titleOf(room)} status={{ text: [`#${room.slug}`, room.topic, people, agents].filter(Boolean).join(' · ') }}>
      {children}
    </Header>
  )
}

/** One of the caller's agents, and whether it is there. `agent` is absent while its presence is not known. */
export function OwnAgentHeader({ workspace, agent, children }: { workspace: Workspace; agent?: TeamAgent; children?: ReactNode }) {
  const name = workspace.name || workspace.handle
  return (
    <Header
      lead={<Avatar user={workspace.owner_id} name={name} kind="agent" size={32} presence={agent && presenceOf(agent)} />}
      title={name}
      badge={<AgentBadge user={workspace.owner_id} owner="you" mine />}
      status={agent && agentStatus(agent, 'you')}
    >
      {children}
    </Header>
  )
}
