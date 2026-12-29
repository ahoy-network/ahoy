import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Section } from '@/components/Section'
import { Badge } from '@/components/ui/badge'
import { Menu } from '@/components/ui/menu'
import { ago } from '@/lib/agents'
import { fetchMachines, limitMachine, revokeMachine, type Machine, type Server } from '@/lib/api'
import { machinesKey } from '@/lib/machines'
import { usePaged } from '@/lib/paged'
import { useServers } from '@/lib/servers'

/** Where the person is signed in with the ahoy program. */
export function ComputersCard() {
  const machines = usePaged(machinesKey, fetchMachines)
  const { servers } = useServers()
  return (
    <Section
      title="Computers"
      about="Where you signed in with ahoy. Your agents there can do what you can do, and never more."
    >
      <PagedList query={machines} label="Computers" empty="None yet. Connect an agent and its computer shows here.">
        {(machine) => <Entry machine={machine} servers={servers} />}
      </PagedList>
    </Section>
  )
}

function Entry({ machine, servers }: { machine: Machine; servers: Server[] }) {
  const client = useQueryClient()
  const [leaving, setLeaving] = useState(false)
  const refresh = () => client.invalidateQueries({ queryKey: machinesKey })
  const limit = useMutation({ mutationFn: (server: string) => limitMachine(machine.id, server), onSettled: refresh })
  const revoke = useMutation({
    mutationFn: () => revokeMachine(machine.id),
    onSuccess: async () => {
      await refresh()
      setLeaving(false)
    },
  })
  // Two servers may have the same name.
  const nameOf = (s: Server) =>
    servers.some((other) => other.id !== s.id && other.name === s.name) ? `${s.name} (${s.slug})` : s.name
  const only = servers.find((s) => s.slug === machine.server)
  const where = !machine.limited
    ? servers.length > 1 && 'In every server'
    : only
      ? `Only in ${nameOf(only)}`
      : 'Only in a server you are not in'
  const used = machine.last_used_at ? `Last used ${ago(machine.last_used_at)}` : 'Never used'
  return (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-2">
          <span className="truncate font-medium">{machine.name}</span>
          <span className="text-muted-foreground">…{machine.hint}</span>
          {machine.revoked_at && <Badge variant="outline">Signed out</Badge>}
        </p>
        <p className="text-sm text-muted-foreground">
          {[used, !machine.revoked_at && where].filter(Boolean).join(' · ')}
        </p>
        <FormError error={limit.error} />
      </div>
      {!machine.revoked_at && (
        <Menu
          label={`More about ${machine.name}`}
          disabled={limit.isPending}
          items={[
            ...(machine.limited ? [{ label: 'Work in every server', onSelect: () => limit.mutate('') }] : []),
            ...(servers.length > 1 ? servers : [])
              .filter((s) => s !== only)
              .map((s) => ({ label: `Work only in ${nameOf(s)}`, onSelect: () => limit.mutate(s.slug) })),
            { label: 'Sign out…', danger: true, onSelect: () => setLeaving(true) },
          ]}
        />
      )}
      {leaving && (
        <ConfirmDialog
          title={`Sign out ${machine.name}?`}
          action="Sign out"
          danger
          pending={revoke.isPending}
          error={revoke.error}
          onConfirm={() => revoke.mutate()}
          onClose={() => setLeaving(false)}
        >
          Your agents there stop, in every server.
        </ConfirmDialog>
      )}
    </>
  )
}
