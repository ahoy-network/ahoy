import { useState } from 'react'

import { Button } from '@/components/ui/button'

/** What to run in a machine to connect it. It is the only time that its key is on screen. */
export function MachineKey({ name, secret }: { name: string; secret: string }) {
  const [copied, setCopied] = useState(false)
  const command = [
    'docker run -d --name ahoy-runner --restart unless-stopped --init',
    '--add-host host.docker.internal:host-gateway -v /var/run/docker.sock:/var/run/docker.sock',
    `-e AHOY_URL=${window.location.origin} -e AHOY_RUNNER_KEY=${secret} ghcr.io/ahoy-network/ahoy-runner:0`,
  ].join(' ')
  return (
    <div role="status" className="space-y-2 rounded-lg border border-primary p-3">
      <p className="text-sm font-medium">Run this on {name}, which only needs Docker. The key is only for that machine, and is not shown again.</p>
      <code className="block rounded bg-muted p-2 text-sm break-all">{command}</code>
      <p className="text-[13px] text-muted-foreground">
        If it is the one where Ahoy runs with its Docker Compose, put <code>AHOY_RUNNER_KEY</code> in <code>deploy/.env</code> and run <code>make up</code> instead.
      </p>
      <Button type="button" size="sm" variant="outline" onClick={() => void navigator.clipboard.writeText(command).then(() => setCopied(true))}>
        {copied ? 'Copied' : 'Copy'}
      </Button>
    </div>
  )
}
