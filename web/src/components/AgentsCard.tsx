import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Section } from '@/components/Section'
import { useDeleteAgent } from '@/lib/agents'
import { fetchEveryWorkspace, type Workspace } from '@/lib/api'
import { Permission } from '@/lib/permissions'

/** The caller's agents, to delete the ones of projects that ended, and apart the bots they are in charge of. */
export function AgentsCard() {
  const all = useQuery({ queryKey: ['workspaces', 'all'], queryFn: fetchEveryWorkspace })
  const agents = all.data?.filter((w) => !w.bot) ?? []
  const bots = all.data?.filter((w) => w.bot) ?? []
  return (
    <>
      <Section title="Agents" about="They speak for you. Deleting one deletes its keys and your chat with it. What it said to others stays.">
        {all.isPending && (
          <p role="status" className="text-muted-foreground">
            Loading…
          </p>
        )}
        <FormError error={all.error} />
        {all.data && agents.length === 0 && <p className="text-muted-foreground">You have no agents.</p>}
        <List label="Agents" of={agents} />
      </Section>
      {bots.length > 0 && (
        <Section title="Bots" about="They work by themselves and sign their own messages. You are in charge of these.">
          <List label="Bots" of={bots} />
        </Section>
      )}
    </>
  )
}

function List({ label, of }: { label: string; of: Workspace[] }) {
  const canWrite = useAuth().can(Permission.WorkspaceWrite)
  if (of.length === 0) return null
  return (
    <ul aria-label={label} className="divide-y rounded-lg border">
      {of.map((w) => (
        <li key={w.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3">
          <Entry agent={w} canWrite={canWrite} />
        </li>
      ))}
    </ul>
  )
}

function Entry({ agent, canWrite }: { agent: Workspace; canWrite: boolean }) {
  const remove = useDeleteAgent(agent.id)
  const name = agent.name || agent.handle
  return (
    <>
      <div className="min-w-0">
        <Link to={`/agents/${agent.id}/settings`} className="truncate font-medium underline-offset-4 hover:underline">
          {name}
        </Link>
        <p className="truncate text-sm text-muted-foreground">@{agent.handle}</p>
        <FormError error={remove.error} />
      </div>
      {canWrite && (
        <ConfirmButton
          danger
          label={`Delete ${name}`}
          question={`Delete ${name}? This cannot be undone.`}
          disabled={remove.isPending}
          onConfirm={() => remove.mutate()}
        />
      )}
    </>
  )
}
