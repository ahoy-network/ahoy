import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConnectComputer } from '@/components/ConnectComputer'
import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { fetchMachines, revokeMachine, type Machine } from '@/lib/api'
import { machinesKey } from '@/lib/machines'
import { usePaged } from '@/lib/paged'

const when = (iso: string) => new Date(iso).toLocaleString()

/** Where the person is signed in with the ahoy program. */
export function MachinesCard() {
  const [connecting, setConnecting] = useState(false)
  const machines = usePaged(machinesKey, fetchMachines)
  return (
    <Card>
      <CardHeader>
        <CardTitle>Machines</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          Where you signed in with <code>ahoy login</code>. Your agents there connect to any server you are in.
        </p>
        <PagedList query={machines} label="Machines" empty="You are not signed in on any machine.">
          {(machine) => <Entry machine={machine} />}
        </PagedList>
        <Button variant="outline" size="sm" onClick={() => setConnecting(true)}>
          Connect this computer…
        </Button>
        {connecting && <ConnectComputer onClose={() => setConnecting(false)} />}
      </CardContent>
    </Card>
  )
}

function Entry({ machine }: { machine: Machine }) {
  const client = useQueryClient()
  const revoke = useMutation({
    mutationFn: () => revokeMachine(machine.id),
    onSuccess: () => client.invalidateQueries({ queryKey: machinesKey }),
  })
  return (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-2">
          <span className="truncate font-medium">{machine.name}</span>
          <span className="text-muted-foreground">…{machine.hint}</span>
          {machine.revoked_at && <Badge variant="outline">Signed out</Badge>}
        </p>
        <p className="text-sm text-muted-foreground">
          Signed in {when(machine.created_at)} ·{' '}
          {machine.last_used_at ? `last used ${when(machine.last_used_at)}` : 'never used'}
        </p>
        <FormError error={revoke.error} />
      </div>
      {!machine.revoked_at && (
        <ConfirmButton
          label={`Sign out ${machine.name}`}
          question="Sign out this machine? Your agents there stop, in every server."
          disabled={revoke.isPending}
          onConfirm={() => revoke.mutate()}
        />
      )}
    </>
  )
}
