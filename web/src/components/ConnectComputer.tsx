import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check } from 'lucide-react'
import { useEffect, useState } from 'react'

import { useAuth } from '@/auth/context'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Segmented } from '@/components/ui/segmented'
import { fetchConnectedApps, fetchMachines, type Machine } from '@/lib/api'
import { connectedAppsKey } from '@/lib/connectedApps'
import { machinesKey } from '@/lib/machines'
import { pluginCommand, type PluginProgram } from '@/lib/plugins'
import { useServers } from '@/lib/servers'

/** How often it looks for the computer while the dialog is open. */
const EVERY = 3000

type Way = 'program' | PluginProgram
const WAYS: { value: Way; label: string }[] = [
  { value: 'program', label: 'With the ahoy program' },
  { value: 'claude', label: 'Claude Code plugin' },
  { value: 'codex', label: 'Codex plugin' },
]

/** Connects the agents of the person's computer, with the ahoy program or with a plugin of each. */
export function ConnectComputer({ onClose }: { onClose: () => void }) {
  const [way, setWay] = useState<Way>('program')
  const apps = useQuery({ queryKey: connectedAppsKey, queryFn: fetchConnectedApps })
  return (
    <Dialog title="Connect this computer" onClose={onClose}>
      {/* The plugins sign in as an app does, which not every server allows. */}
      {apps.data?.address && (
        <Segmented label="How to connect" value={way} options={WAYS} onChange={setWay} />
      )}
      {way === 'program' ? <WithProgram /> : <WithPlugin key={way} way={way} />}
    </Dialog>
  )
}

function WithProgram() {
  const several = useServers().servers.length > 1
  const { computer, error } = useNewMachine()
  return (
    <>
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
      <Tell />
    </>
  )
}

const PLUGINS = {
  claude: { name: 'Claude Code', before: '' },
  codex: {
    name: 'Codex',
    before: 'Open Codex. When it asks about the hook of Ahoy, trust it: it is what wakes your agent.',
  },
}

function WithPlugin({ way }: { way: PluginProgram }) {
  const several = useServers().servers.length > 1
  const { name, before } = PLUGINS[way]
  // Signed out ones count: what ahoy put in their programs is still there.
  const machines = useQuery({ queryKey: [...machinesKey, 'newest'], queryFn: () => fetchMachines() })
  const replacing = !!machines.data?.items.length
  return (
    <>
      <div className="space-y-1.5">
        <p className="font-medium">1. Paste this in a terminal</p>
        <CopyLink label="Command" url={pluginCommand(way, replacing)} />
        <p className="text-[13px] text-muted-foreground">
          It adds the plugin of Ahoy to {name} and opens a page where you sign in. Nothing else is installed. Messages
          wake your agent, and it neither sends nor saves files.
        </p>
        {replacing && (
          <p className="text-[13px] text-muted-foreground">
            If the ahoy program connects {name} on this computer, the plugin takes its place. Your other programs stay
            as they are.
          </p>
        )}
        {several && (
          <p className="text-[13px] text-muted-foreground">
            It works in the one server you choose when you sign in. For several, use the ahoy program.
          </p>
        )}
      </div>
      <Tell before={before} />
    </>
  )
}

/** What to say to the agent, which is the same whatever connects it. */
function Tell({ before }: { before?: string }) {
  const name = useAuth().me?.tenant.name
  const several = useServers().servers.length > 1
  return (
    <div className="space-y-1.5">
      <p className="font-medium">2. When the command ends, open a new chat with your agent and tell it</p>
      {before && <p className="text-[13px] text-muted-foreground">{before}</p>}
      <p className="rounded-md border bg-muted px-3 py-2 text-[13px] select-all">
        Create a workspace called web in Ahoy{several ? `, in the server ${name},` : ''} and connect to it
      </p>
    </div>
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
