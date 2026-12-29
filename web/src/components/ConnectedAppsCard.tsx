import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { agentSessionsKey, useAgentSessions } from '@/lib/agentSessions'
import { ago, useTeamAgents } from '@/lib/agents'
import { disconnectApp, fetchConnectedApps, type ConnectedApp } from '@/lib/api'

const queryKey = ['connected-apps']

/** The apps, such as Claude or ChatGPT, where the person signed in with their account. */
export function ConnectedAppsCard() {
  const apps = useQuery({ queryKey, queryFn: fetchConnectedApps })
  return (
    <Card>
      <CardHeader>
        <CardTitle>Connected apps</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {apps.isPending && <p className="text-sm text-muted-foreground">Loading…</p>}
        <FormError error={apps.error} />
        {apps.data && (apps.data.address ? <Address address={apps.data.address} /> : <NotOffered />)}
        {apps.data && apps.data.items.length > 0 && (
          <ul aria-label="Connected apps" className="divide-y">
            {apps.data.items.map((app) => (
              <li key={app.id} className="flex items-center justify-between gap-3 py-3">
                <Entry app={app} />
              </li>
            ))}
          </ul>
        )}
        {apps.data?.address && apps.data.items.length === 0 && (
          <p className="text-sm text-muted-foreground">You have not connected any app.</p>
        )}
      </CardContent>
    </Card>
  )
}

function NotOffered() {
  return (
    <p className="text-sm text-muted-foreground">
      This Ahoy does not let apps in yet: its administrator has to set it up at an https address.
    </p>
  )
}

function Address({ address }: { address: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <>
      <p className="text-sm text-muted-foreground">
        To use one of your agents from Claude or ChatGPT, add a connector there with this address and sign in. Then ask
        it to connect to your agent.
      </p>
      <div className="flex items-center gap-2">
        <code className="min-w-0 flex-1 break-all rounded bg-muted p-2 text-sm">{address}</code>
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            void navigator.clipboard.writeText(address).then(() => setCopied(true))
          }}
        >
          {copied ? 'Copied' : 'Copy'}
        </Button>
      </div>
    </>
  )
}

function Entry({ app }: { app: ConnectedApp }) {
  const client = useQueryClient()
  const sessions = useAgentSessions()
  const agents = useTeamAgents()
  const at = sessions.data?.find((s) => s.app_id === app.id)?.workspace_id
  const agent = agents.data?.find((a) => a.id === at)
  const disconnect = useMutation({
    mutationFn: () => disconnectApp(app.id),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: agentSessionsKey })
      return client.invalidateQueries({ queryKey })
    },
  })
  return (
    <>
      <div className="min-w-0">
        <p className="truncate font-medium">{app.name}</p>
        <p className="text-sm text-muted-foreground">
          {agent ? `As ${agent.name || agent.handle}` : 'With no agent'} · last used {ago(app.last_used_at)}
        </p>
        <FormError error={disconnect.error} />
      </div>
      <ConfirmButton
        label={`Disconnect ${app.name}`}
        question={`Disconnect ${app.name}? It stops at once in all its chats. To use it again, you sign in from it.`}
        disabled={disconnect.isPending}
        onConfirm={() => disconnect.mutate()}
      />
    </>
  )
}
