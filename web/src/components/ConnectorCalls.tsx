import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AskCard } from '@/components/AskCard'
import { Avatar } from '@/components/Avatar'
import { DontAskAgain } from '@/components/DontAskAgain'
import { FormError } from '@/components/Field'
import { Refuse } from '@/components/Refuse'
import { Button } from '@/components/ui/button'
import { decideConnectorCall, type ConnectorCall } from '@/lib/api'
import { inboxKeys } from '@/lib/inbox'
import { nameOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'

const text = (value: unknown) => (typeof value === 'string' ? value : JSON.stringify(value))

const SHORT = 40 // characters of what goes beside the rest

const DAY = 24 * 60 * 60 * 1000 // what the server waits for a decision

const until = (call: ConnectorCall) =>
  new Date(Date.parse(call.created_at) + DAY).toLocaleString('en', { weekday: 'short', hour: 'numeric', minute: '2-digit' })

/** What was decided about a call, and what came of it. */
function outcome(call: ConnectorCall): string {
  const what = `${call.tool.replaceAll('_', ' ')} in ${call.connector}`
  switch (call.state) {
    case 'refused':
      return `You did not allow ${what}.`
    case 'done':
      return `Done: ${what}.${call.result ? ` ${call.result}` : ''}`
    case 'failed':
      return `It failed: ${what}. ${call.result ?? ''}`
  }
  return `You approved ${what}, and ${call.connector} did not say whether it was done. Look before you ask again.`
}

/** Something an agent asks a connector to do, for its owner to decide. */
export function ConnectorAsk({ call, onDecided }: { call: ConnectorCall; onDecided: (note: string) => void }) {
  const me = useAuth().me?.user.id ?? ''
  const client = useQueryClient()
  const [refusing, setRefusing] = useState(false)
  const [always, setAlways] = useState(false)
  const decide = useMutation({
    mutationFn: (decision: { approve: boolean; reason?: string; always?: boolean }) => decideConnectorCall(call.id, decision),
    onSuccess: (made) => onDecided(outcome(made)),
    // Also after a refusal of the server: it may have been decided elsewhere.
    onSettled: () => client.invalidateQueries({ queryKey: inboxKeys.calls }),
  })
  const agent = nameOf(call.agent)
  const given = Object.entries(call.arguments)
  return (
    <AskCard
      label={`${agent} in ${call.connector}`}
      face={<Avatar user={me} agent={call.agent.workspace_id} name={agent} kind="agent" size={28} />}
      at={call.created_at}
      title={
        <>
          <b className="font-semibold">{agent}</b> wants to <b className="font-semibold">{call.tool.replaceAll('_', ' ')}</b> in{' '}
          <Link to={`/rooms/${call.room_id}`} className="hover:underline">
            {call.connector}
          </Link>
          {call.for && ` for ${call.for} (${call.for_id})`}
        </>
      }
    >
      {given.length > 0 && (
        <dl className="flex max-h-60 flex-wrap gap-x-4 gap-y-1 overflow-y-auto text-sm">
          {given.map(([name, value]) => (
            <div key={name} className={cn('flex min-w-0 gap-1.5', text(value).length > SHORT && 'basis-full')}>
              <dt className="shrink-0 text-muted-foreground">{name}</dt>
              <dd className="min-w-0 break-words whitespace-pre-wrap">{text(value)}</dd>
            </div>
          ))}
        </dl>
      )}
      {refusing ? (
        <Refuse
          label="Don’t allow"
          agent={agent}
          disabled={decide.isPending}
          onRefuse={(reason) => decide.mutate({ approve: false, reason: reason || undefined })}
          onCancel={() => setRefusing(false)}
        />
      ) : (
        <>
          {call.always && (
            <DontAskAgain checked={always} disabled={decide.isPending} onChange={setAlways}>
              Don’t ask again to {call.tool.replaceAll('_', ' ')} in {call.connector}
            </DontAskAgain>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" disabled={decide.isPending} onClick={() => decide.mutate({ approve: true, always: always || undefined })}>
              {decide.isPending ? 'Waiting for it…' : 'Approve'}
            </Button>
            <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => setRefusing(true)}>
              Don’t allow
            </Button>
            <p title="If you do not decide before, it is not done." className="ml-auto text-xs text-faint">
              Until {until(call)}
            </p>
          </div>
        </>
      )}
      <FormError error={decide.error} />
    </AskCard>
  )
}

/** What agents of the caller ask to do about a message, under it. Only the caller sees it. */
export function AskedHere({ calls }: { calls: ConnectorCall[] }) {
  const [notes, setNotes] = useState<string[]>([])
  if (calls.length === 0 && notes.length === 0) return null
  return (
    <div data-no-hold className="my-1.5 max-w-[600px] space-y-1.5 select-text">
      {calls.map((c) => (
        <div key={c.id} className="rounded-lg border bg-card p-3">
          <p className="mb-2 text-xs text-faint">Only you see it</p>
          <ConnectorAsk call={c} onDecided={(note) => setNotes((now) => [...now, note])} />
        </div>
      ))}
      {notes.map((n, i) => (
        <p key={i} role="status" className="text-[13px] text-muted-foreground">
          {n}
        </p>
      ))}
    </div>
  )
}
