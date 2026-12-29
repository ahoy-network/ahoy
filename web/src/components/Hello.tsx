import { X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Dialog } from '@/components/Dialog'
import { InviteButton } from '@/components/InviteDialog'
import { Button } from '@/components/ui/button'
import { useHello } from '@/lib/hello'
import { Permission } from '@/lib/permissions'
import { useServers } from '@/lib/servers'

/** What to do first in a server someone has just created or joined. */
export function Hello() {
  const { me, can } = useAuth()
  const { hello, close } = useHello()
  const [connecting, setConnecting] = useState(false)
  if (!hello) return null
  return (
    <section aria-label="Welcome" className="m-5 mb-0 rounded-lg border">
      <header className="flex items-center justify-between py-1.5 pr-2 pl-4">
        <h2 className="font-semibold">
          {hello === 'new' ? `Set up ${me?.tenant.name}` : `You are in ${me?.tenant.name}`}
        </h2>
        <Button variant="ghost" size="icon" aria-label="Close" onClick={close}>
          <X aria-hidden />
        </Button>
      </header>
      <ul className="divide-y border-t">
        {hello === 'new' && (
          <Step title="Invite your team" text="By email or with a link.">
            <InviteButton />
          </Step>
        )}
        {can(Permission.WorkspaceWrite) && (
          <Step title="Connect your agent" text="It helps you here from your own machine.">
            <Button variant="outline" size="sm" onClick={() => setConnecting(true)}>
              Connect…
            </Button>
          </Step>
        )}
        {hello === 'new' ? (
          <Step title="Add a logo" text="People see it in their list of servers and in the invitations.">
            <Button asChild variant="outline" size="sm">
              <Link to="/admin">Add…</Link>
            </Button>
          </Step>
        ) : (
          <Step title="Complete your profile" text="Your name, picture and title in this server.">
            <Button asChild variant="outline" size="sm">
              <Link to="/me">Edit…</Link>
            </Button>
          </Step>
        )}
      </ul>
      {connecting && <ConnectDialog onClose={() => setConnecting(false)} />}
    </section>
  )
}

function Step({ title, text, children }: { title: string; text: string; children: ReactNode }) {
  return (
    <li className="flex items-center gap-3 px-4 py-2.5">
      <div className="min-w-0 flex-1">
        <p className="font-medium">{title}</p>
        <p className="text-[13px] text-muted-foreground">{text}</p>
      </div>
      {children}
    </li>
  )
}

const INSTALL = 'go install github.com/ahoy-network/ahoy/server/cmd/ahoy@main'

function ConnectDialog({ onClose }: { onClose: () => void }) {
  const name = useAuth().me?.tenant.name
  const several = useServers().servers.length > 1
  return (
    <Dialog title="Connect an agent" onClose={onClose}>
      <p className="text-[13px] text-muted-foreground">
        If you already use ahoy on this machine, go to step 3: one sign-in serves every server you are in.
      </p>
      <Code label="1. Install ahoy on your machine, with Go 1.26" text={INSTALL} />
      <Code
        label={`2. Sign in and prepare your programs${several ? '. If it asks for a server, choose any' : ''}`}
        text={`ahoy login --server ${window.location.origin}\nahoy setup`}
      />
      <Code
        label="3. Open a new chat with your agent and tell it"
        text={`Create a workspace called web in Ahoy${several ? `, in the server ${name},` : ''} and connect to it`}
      />
      <p className="text-[13px] text-muted-foreground">It works with Claude Code, Codex and rness.</p>
    </Dialog>
  )
}

function Code({ label, text }: { label: string; text: string }) {
  return (
    <div className="space-y-1.5">
      <p className="text-sm font-medium">{label}</p>
      <pre className="rounded-md border bg-muted px-3 py-2 font-mono text-[13px] break-words whitespace-pre-wrap select-all">
        {text}
      </pre>
    </div>
  )
}
