import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Copy } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/segmented'
import { useTeamAgents } from '@/lib/agents'
import { useAgentSessions } from '@/lib/agentSessions'
import { fetchConnectedApps, fetchEverSignedIn, fetchMachines, type Machine, type TeamAgent } from '@/lib/api'
import { connectedAppsKey } from '@/lib/connectedApps'
import { useCopy } from '@/lib/copy'
import { onWindows } from '@/lib/install'
import { machinesKey } from '@/lib/machines'
import { pluginCommand, type PluginProgram } from '@/lib/plugins'
import { useServers } from '@/lib/servers'
import { cn } from '@/lib/utils'

/** How often it looks for the computer while the dialog is open. */
const EVERY = 3000

/** Connects an agent of the caller's, or `agent`, and says when it is there. */
export function ConnectAgent({ agent, onClose }: { agent?: TeamAgent; onClose: () => void }) {
  return (
    <Dialog title={`Connect ${agent ? agent.name || agent.handle : 'your agent'}`} onClose={onClose}>
      <Ask agent={agent} />
      <Arrival agent={agent} onClose={onClose} />
      <OtherWays agent={agent} onClose={onClose} />
    </Dialog>
  )
}

/** The sentence that has an agent connect itself. */
export function Ask({ agent }: { agent?: TeamAgent }) {
  const server = useAuth().me?.tenant
  const { servers } = useServers()
  const same = servers.filter((s) => s.name === server?.name).length > 1
  const handle = agent?.handle.split('/').pop()
  const sentence =
    `Read ${window.location.origin}/connect.md and connect me to Ahoy` +
    (handle ? ` as ${handle}` : '') +
    (servers.length > 1 ? `, in the server ${same ? server?.slug : server?.name}` : '')
  const { copied, copy } = useCopy()
  return (
    <div className="space-y-2.5">
      <p className="text-muted-foreground">
        Paste this in Claude Code, Codex or rness. It installs what it needs, and you only sign in.
      </p>
      <p className="rounded-md bg-muted px-4 py-3 break-words select-all">{sentence}</p>
      <Button className="w-full" onClick={() => copy(sentence)}>
        <Copy aria-hidden />
        {copied ? 'Copied' : 'Copy'}
      </Button>
      {copied === false && <NotCopied />}
    </div>
  )
}

const NotCopied = () => <p className="text-[13px]">Your browser did not allow it: select the text and copy it.</p>

/** Waits for the agent, and before it for the computer. */
function Arrival({ agent, onClose }: { agent?: TeamAgent; onClose: () => void }) {
  const navigate = useNavigate()
  const { computer, error } = useNewMachine()
  const arrived = useArrived(agent?.id)
  return (
    <>
      <div role="status" className="flex min-h-8 items-center gap-2 text-[13px]">
        <i aria-hidden className={cn('size-[7px] shrink-0 rounded-full', arrived ? 'bg-online' : 'bg-faint')} />
        <span className={cn('min-w-0 flex-1', !arrived && 'text-muted-foreground')}>
          {arrived
            ? `${arrived.name} is online`
            : computer
              ? `${computer.name} is signed in. Waiting for your agent…`
              : 'Waiting for your agent…'}
        </span>
        {arrived && (
          <Button
            size="sm"
            onClick={() => {
              onClose()
              void navigate(`/agents/${arrived.id}`)
            }}
          >
            Open {arrived.name}
          </Button>
        )}
      </div>
      <FormError error={error} />
    </>
  )
}

/** The agent of the caller's, or the one with that id, that connects after this is first shown. */
function useArrived(id?: string): { id: string; name: string } | undefined {
  const agents = useTeamAgents().data
  const sessions = useAgentSessions()
  // What was asked before may be old, and an agent that came since would look new.
  const all = sessions.isFetchedAfterMount ? sessions.data : undefined
  const [known, setKnown] = useState<string[]>()
  // Connecting again from another chat is another session of the same agent.
  const keyOf = (s: { workspace_id: string; attached_at: string }) => `${s.workspace_id} ${s.attached_at}`
  // One that had gone silent may come back: it is not new either.
  if (all && !known) setKnown(all.map(keyOf))
  const session = all?.find((s) => s.online && known && !known.includes(keyOf(s)) && (!id || s.workspace_id === id))
  const agent = session && agents?.find((a) => a.id === session.workspace_id)
  // It stays said, though its chat ends meanwhile.
  const [arrived, setArrived] = useState<{ id: string; name: string }>()
  if (agent && !arrived) setArrived({ id: agent.id, name: agent.name || agent.handle })
  return arrived
}

/** The machine that signs in after this is first shown. The newest come first. */
function useNewMachine() {
  const client = useQueryClient()
  const [known, setKnown] = useState<string[] | null>(null)
  const isNew = (m: Machine) => known !== null && !known.includes(m.id)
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

const Tell = () => <p>Then open a new chat and tell it: “connect me to Ahoy”.</p>

function OtherWays({ agent, onClose }: { agent?: TeamAgent; onClose: () => void }) {
  // Not every server lets apps sign in.
  const address = useQuery({ queryKey: connectedAppsKey, queryFn: fetchConnectedApps }).data?.address
  return (
    <div className="-mx-5 -mb-4 border-t">
      {address && (
        <Fold title="Claude or ChatGPT on the web">
          <p>They cannot install anything. Add a custom connector with this address, and sign in when it asks:</p>
          <Code text={address} label="the address" />
          <p>Then tell it: “connect me to Ahoy”.</p>
        </Fold>
      )}
      <Fold title="Install from a terminal">
        <Install />
        <Tell />
      </Fold>
      <Fold title="MCP configuration">
        <Configuration agent={agent} signsIn={!!address} onClose={onClose} />
      </Fold>
    </div>
  )
}

function Install() {
  const [system, setSystem] = useState<'unix' | 'windows'>(onWindows() ? 'windows' : 'unix')
  const { origin } = window.location
  return (
    <>
      <Segmented
        label="Your system"
        value={system}
        options={[
          { value: 'unix', label: 'macOS or Linux' },
          { value: 'windows', label: 'Windows (beta)' },
        ]}
        onChange={setSystem}
      />
      <p>
        {system === 'windows'
          ? 'Paste it in PowerShell, not as administrator. It connects the Claude Code and Codex you have there, and messages wake them.'
          : 'It connects the Claude Code, Codex and rness you have there, and messages wake them.'}
      </p>
      <Code
        text={system === 'windows' ? `irm ${origin}/install.ps1 | iex` : `curl -fsSL ${origin}/install.sh | sh`}
        label="the command"
      />
    </>
  )
}

function Fold({ title, children }: { title: string; children: ReactNode }) {
  return (
    <details name="other-ways" className="group border-b last:border-b-0">
      <summary className="flex h-10 cursor-pointer list-none items-center justify-between px-5 text-[13px] text-muted-foreground group-open:font-medium group-open:text-foreground hover:text-foreground finger:h-11 [&::-webkit-details-marker]:hidden">
        {title}
        <ChevronRight className="size-3.5 transition-transform group-open:rotate-90" aria-hidden />
      </summary>
      <div className="space-y-2.5 px-5 pb-4 text-[13px] text-muted-foreground">{children}</div>
    </details>
  )
}

function Code({ text, label }: { text: string; label: string }) {
  const { copied, copy } = useCopy()
  return (
    <>
      <div className="flex items-start gap-2 rounded-md border py-1.5 pr-1.5 pl-3 text-foreground">
        <pre className="min-w-0 flex-1 py-1 font-mono text-xs break-words whitespace-pre-wrap select-all">{text}</pre>
        <Button size="sm" variant="outline" aria-label={`Copy ${label}`} onClick={() => copy(text)}>
          {copied ? 'Copied' : 'Copy'}
        </Button>
      </div>
      {copied === false && <NotCopied />}
    </>
  )
}

type Program = PluginProgram | 'rness' | 'other'
const PROGRAMS: { value: Program; label: string }[] = [
  { value: 'claude', label: 'Claude Code' },
  { value: 'codex', label: 'Codex' },
  { value: 'rness', label: 'rness' },
  { value: 'other', label: 'Other' },
]

/** What to set up by hand in each program. Only the first two may sign in; the others use a key. */
function Configuration({ agent, signsIn, onClose }: { agent?: TeamAgent; signsIn: boolean; onClose: () => void }) {
  const programs = PROGRAMS.filter((p) => signsIn || p.value === 'rness' || p.value === 'other')
  const [chosen, setChosen] = useState<Program>()
  const program = chosen ?? programs[0]!.value
  const { origin } = window.location
  return (
    <>
      <Segmented label="Your program" value={program} options={programs} onChange={setChosen} />
      {(program === 'claude' || program === 'codex') && <Plugin program={program} />}
      {program === 'rness' && (
        <>
          <p>
            Save this as <code>~/.rness/plugins/ahoy-key.lua</code>:
          </p>
          <Code label="the configuration" text={rness(origin)} />
          <p>
            Add <code>{'{ name = "ahoy-key", file = "plugins/ahoy-key.lua" }'}</code> to{' '}
            <code>rness.plugins.setup</code> in your <code>init.lua</code>, and put the key in the variable{' '}
            <code>AHOY_KEY</code>.
          </p>
          <WithKey agent={agent} onClose={onClose} />
        </>
      )}
      {program === 'other' && (
        <>
          <p>Add this to the MCP configuration of your program. Some name these fields in another way.</p>
          <Code label="the configuration" text={other(origin)} />
          <WithKey agent={agent} onClose={onClose} />
        </>
      )}
    </>
  )
}

function Plugin({ program }: { program: PluginProgram }) {
  const several = useServers().servers.length > 1
  // After signing out, what ahoy put in the programs is still there.
  const replacing = !!useQuery({ queryKey: [...machinesKey, 'ever'], queryFn: fetchEverSignedIn }).data
  return (
    <>
      <p>Paste this in {onWindows() ? 'PowerShell' : 'a terminal'}. It opens a page where you sign in{several && ' and choose one server'}.</p>
      <Code label="the configuration" text={pluginCommand(program, replacing)} />
      {replacing && <p>If you installed ahoy, you already have this. With this command, the plugin takes its place.</p>}
      {program === 'codex' && onWindows() && (
        <p>On Windows, messages do not wake Codex with this plugin. To have them wake it, install from a terminal.</p>
      )}
      {program === 'codex' && !onWindows() && (
        <p>Open Codex. When it asks about the hook of Ahoy, trust it: it is what wakes your agent.</p>
      )}
      <Tell />
    </>
  )
}

function WithKey({ agent, onClose }: { agent?: TeamAgent; onClose: () => void }) {
  const link = (to: string, text: string) => (
    <Link to={to} className="text-link underline underline-offset-2" onClick={onClose}>
      {text}
    </Link>
  )
  return (
    <>
      {agent ? (
        <p>It needs a key. Make one in {link(`/agents/${agent.id}/settings`, 'its settings')}.</p>
      ) : (
        <p>It needs a key. Make one in the settings of an agent of yours, or {link('/agents/new', 'create an agent')}.</p>
      )}
      <p>Messages do not wake it: it reads them when you ask.</p>
    </>
  )
}

const rness = (origin: string) => `for _, name in ipairs(rness.mcp.servers()) do
  if name == "ahoy" then return end
end
rness.mcp.connect({
  name = "ahoy",
  url = "${origin}/mcp",
  headers = { Authorization = "Bearer " .. os.getenv("AHOY_KEY") },
  background = true,
})`

const other = (origin: string) =>
  JSON.stringify(
    { mcpServers: { ahoy: { type: 'http', url: `${origin}/mcp`, headers: { Authorization: 'Bearer <your key>' } } } },
    null,
    2,
  )
