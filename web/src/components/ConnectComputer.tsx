import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check } from 'lucide-react'
import { useEffect, useState } from 'react'

import { useAuth } from '@/auth/context'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { fetchMachines, type Machine } from '@/lib/api'
import { machinesKey } from '@/lib/machines'
import { useServers } from '@/lib/servers'

/** How often it looks for the computer while the dialog is open. */
const EVERY = 3000

/** Installs ahoy on the person's computer with one command, and says when it is signed in. */
export function ConnectComputer({ onClose }: { onClose: () => void }) {
  const name = useAuth().me?.tenant.name
  const several = useServers().servers.length > 1
  const { computer, error } = useNewMachine()
  return (
    <Dialog title="Connect this computer" onClose={onClose}>
      <div className="space-y-1.5">
        <p className="font-medium">1. Paste this in a terminal</p>
        <CopyLink label="Command" url={`curl -fsSL ${window.location.origin}/install.sh | sh`} />
        <p className="text-[13px] text-muted-foreground">
          It installs ahoy, opens a page where you approve this computer, and connects the Claude Code, Codex and rness
          you have here. It asks before changing them. For macOS and Linux.
        </p>
        {several && (
          <p className="text-[13px] text-muted-foreground">
            If it asks for a server, choose any: one sign-in serves every server you are in.
          </p>
        )}
      </div>
      <div role="status" className="rounded-md border bg-muted px-3 py-2 text-[13px]">
        {computer ? (
          <p className="flex items-center gap-2 font-medium">
            <Check aria-hidden className="size-4" /> {computer.name} is signed in
          </p>
        ) : (
          <p className="text-muted-foreground">
            Waiting for this computer… If ahoy is already signed in here, go to step 2.
          </p>
        )}
      </div>
      <FormError error={error} />
      <div className="space-y-1.5">
        <p className="font-medium">2. When the command ends, open a new chat with your agent and tell it</p>
        <p className="rounded-md border bg-muted px-3 py-2 text-[13px] select-all">
          Create a workspace called web in Ahoy{several ? `, in the server ${name},` : ''} and connect to it
        </p>
      </div>
    </Dialog>
  )
}

/** The machine that signs in after this is first shown. The newest come first. */
function useNewMachine() {
  const client = useQueryClient()
  const [known, setKnown] = useState<string[] | null>(null)
  const isNew = (m: Machine) => !m.revoked_at && known !== null && !known.includes(m.id)
  const machines = useQuery({
    queryKey: [...machinesKey, 'newest'],
    queryFn: () => fetchMachines(),
    refetchInterval: (query) => (query.state.data?.items.some(isNew) ? false : EVERY),
    gcTime: 0,
  })
  const items = machines.data?.items
  if (items && !known) setKnown(items.map((m) => m.id))
  const computer = items?.find(isNew)
  const id = computer?.id
  useEffect(() => {
    if (id) void client.invalidateQueries({ queryKey: machinesKey, exact: true })
  }, [client, id])
  return { computer, error: machines.error }
}
