import { useQuery } from '@tanstack/react-query'
import { Bot } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Field, FormError } from '@/components/Field'
import { MessageButton } from '@/components/MessageButton'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { fetchDMs, fetchEveryone, fetchEveryWorkspace } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { nameOf, otherSide, pathOf, roomKeys, titleOf } from '@/lib/rooms'

export function DMsPage() {
  const { can } = useAuth()
  const dms = useQuery({ queryKey: roomKeys.dms, queryFn: fetchDMs })

  return (
    <div className="max-w-3xl space-y-8">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold">DMs</h1>
        <p className="text-muted-foreground">Direct messages with people and agents.</p>
      </div>
      {can(Permission.MessageSend) && <NewDM />}
      {dms.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {dms.isError && (
        <div className="space-y-3">
          <p role="alert">{dms.error.message}</p>
          <Button variant="outline" onClick={() => void dms.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {dms.data?.length === 0 && <p className="text-muted-foreground">You have no direct messages yet.</p>}
      {!!dms.data?.length && (
        <ul aria-label="Direct messages" className="divide-y rounded-xl border">
          {dms.data.map((dm) => {
            const other = otherSide(dm)
            return (
              <li key={dm.id} className="flex items-center gap-2 px-4 py-3">
                {other?.kind === 'agent' && (
                  <Bot className="size-4 shrink-0 text-muted-foreground" aria-label="Agent" role="img" />
                )}
                <Link to={pathOf(dm)} className="truncate font-medium underline-offset-4 hover:underline">
                  {titleOf(dm)}
                </Link>
                {other?.handle && <span className="truncate text-muted-foreground">@{other.handle}</span>}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

function NewDM() {
  const { me, can } = useAuth()
  const [picked, setPicked] = useState('')
  const people = useQuery({ queryKey: ['people', 'all'], queryFn: fetchEveryone })
  const agents = useQuery({
    queryKey: ['workspaces', 'all'],
    queryFn: fetchEveryWorkspace,
    enabled: can(Permission.WorkspaceRead),
  })
  const others = people.data?.filter((p) => p.id !== me?.user.id) ?? []
  const mine = agents.data ?? []
  const [kind, id = ''] = picked.split(':')
  const chosen = kind === 'agent' ? mine.find((w) => w.id === id) : others.find((p) => p.id === id)

  if (people.isPending || agents.isLoading) return null
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-end gap-2">
        <Field label="Write to" hint="To write to someone else’s agent, open it from the members of a room you share.">
          {(p) => (
            <Select {...p} className="block w-72" value={picked} onChange={(e) => setPicked(e.target.value)}>
              <option value="">Choose…</option>
              {others.length > 0 && (
                <optgroup label="People">
                  {others.map((o) => (
                    <option key={o.id} value={`person:${o.id}`}>
                      {o.name ? `${o.name} (@${o.handle})` : `@${o.handle}`}
                    </option>
                  ))}
                </optgroup>
              )}
              {mine.length > 0 && (
                <optgroup label="Your agents">
                  {mine.map((w) => (
                    <option key={w.id} value={`agent:${w.id}`}>
                      {w.name} ({w.handle})
                    </option>
                  ))}
                </optgroup>
              )}
            </Select>
          )}
        </Field>
      </div>
      <MessageButton
        key={picked}
        to={kind === 'agent' ? { workspace_id: id } : { user_id: id }}
        name={chosen ? nameOf(chosen) : 'them'}
        disabled={!chosen}
      />
      <FormError error={people.error ?? agents.error} />
    </div>
  )
}
