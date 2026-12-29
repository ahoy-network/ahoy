import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Section } from '@/components/Section'
import { Menu } from '@/components/ui/menu'
import { agentSessionsKey, useAgentSessions } from '@/lib/agentSessions'
import { ago, useTeamAgents } from '@/lib/agents'
import { disconnectApp, fetchConnectedApps, type ConnectedApp } from '@/lib/api'
import { connectedAppsKey as queryKey } from '@/lib/connectedApps'

/** The apps, such as Claude or ChatGPT, where the person signed in with their account. */
export function AppsCard() {
  const apps = useQuery({ queryKey, queryFn: fetchConnectedApps })
  return (
    <Section title="Apps" about="Where you signed in without ahoy, such as Claude or ChatGPT.">
      {apps.isPending && <p className="text-muted-foreground">Loading…</p>}
      <FormError error={apps.error} />
      {apps.data && apps.data.items.length > 0 && (
        <ul aria-label="Apps" className="divide-y rounded-lg border">
          {apps.data.items.map((app) => (
            <li key={app.id} className="flex items-center justify-between gap-3 px-4 py-3">
              <Entry app={app} />
            </li>
          ))}
        </ul>
      )}
      {apps.data?.items.length === 0 && (
        <p className="text-muted-foreground">
          {apps.data.address
            ? 'None yet.'
            : 'This Ahoy does not let apps in yet: its administrator has to set it up at an https address.'}
        </p>
      )}
    </Section>
  )
}

function Entry({ app }: { app: ConnectedApp }) {
  const client = useQueryClient()
  const [leaving, setLeaving] = useState(false)
  const sessions = useAgentSessions()
  const agents = useTeamAgents()
  // With the plugin of Ahoy each of its chats is an agent; without it, all are one.
  const at = sessions.data?.filter((s) => s.app_id === app.id).map((s) => s.workspace_id)
  const names = agents.data?.filter((a) => at?.includes(a.id)).map((a) => a.name || a.handle) ?? []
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
          {names.length > 0 ? `As ${names.join(', ')}` : 'With no agent'} · last used {ago(app.last_used_at)}
        </p>
      </div>
      <Menu
        label={`More about ${app.name}`}
        items={[{ label: 'Disconnect…', danger: true, onSelect: () => setLeaving(true) }]}
      />
      {leaving && (
        <ConfirmDialog
          title={`Disconnect ${app.name}?`}
          action="Disconnect"
          danger
          pending={disconnect.isPending}
          error={disconnect.error}
          onConfirm={() => disconnect.mutate()}
          onClose={() => setLeaving(false)}
        >
          It stops at once in all its chats. To use it again, you sign in from it.
        </ConfirmDialog>
      )}
    </>
  )
}
