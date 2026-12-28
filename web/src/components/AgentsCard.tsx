import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { fetchWorkspaces, type Workspace } from '@/lib/api'
import { useDeleteAgent } from '@/lib/agents'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'

/** The caller's agents, to delete the ones of projects that ended. */
export function AgentsCard() {
  const agents = usePaged(['workspaces', 'mine'], fetchWorkspaces)
  const canWrite = useAuth().can(Permission.WorkspaceWrite)
  return (
    <Card>
      <CardHeader>
        <CardTitle>Agents</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          Deleting one takes its keys, session, context and your chat with it. What it said to others stays.
        </p>
        <PagedList query={agents} label="Agents" empty="You have no agents.">
          {(agent) => <Entry agent={agent} canWrite={canWrite} />}
        </PagedList>
      </CardContent>
    </Card>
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
          label={`Delete ${name}`}
          question={`Delete ${name}? This cannot be undone.`}
          disabled={remove.isPending}
          onConfirm={() => remove.mutate()}
        />
      )}
    </>
  )
}
