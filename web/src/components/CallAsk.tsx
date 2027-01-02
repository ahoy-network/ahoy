import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AskCard } from '@/components/AskCard'
import { Avatar } from '@/components/Avatar'
import { DontAskAgain } from '@/components/DontAskAgain'
import { FormError } from '@/components/Field'
import { Refuse } from '@/components/Refuse'
import { Button } from '@/components/ui/button'
import { fetchBotSetup, type Decision } from '@/lib/api'
import type { Asked } from '@/lib/asked'
import { botSetupKey } from '@/lib/bots'
import { botTurnsKey } from '@/lib/turns'
import { cn } from '@/lib/utils'

/** What changes the order of the letters around it, or is not seen: with it, something could be read as another thing. */
const HIDDEN = /[\u061c\u200b-\u200f\u202a-\u202e\u2060-\u2069\ufeff]/g
const plain = (s: string) => s.replace(HIDDEN, (c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, '0')}`)
const text = (value: unknown) => plain(typeof value === 'string' ? value : JSON.stringify(value))

const SHORT = 40 // characters of what goes beside the rest

const ends = (call: Asked) => new Date(call.until).toLocaleString('en', { weekday: 'short', hour: 'numeric', minute: '2-digit' })

interface Props {
  call: Asked
  /** It is shown in the conversation that it is about. */
  here?: boolean
  onDecided: (note: string) => void
}

export function CallAsk(props: Props) {
  return props.call.hands ? <HandsAsk {...props} hands={props.call.hands} /> : <ToDecide {...props} />
}

/** Something that a bot needs its person to do with their own hands. */
function HandsAsk({ call, here, hands, onDecided }: Props & { hands: NonNullable<Asked['hands']> }) {
  const me = useAuth().me?.user.id ?? ''
  const client = useQueryClient()
  const [refusing, setRefusing] = useState(false)
  const { workspace_id: bot, name } = call.agent
  const setup = useQuery({ queryKey: botSetupKey(bot), queryFn: () => fetchBotSetup(bot), retry: false })
  const page = setup.data?.pages.find((p) => p.beside === 'turns' && p.addresses.length > 0)
  const answer = useMutation({
    mutationFn: (decision: Decision) => call.decide(decision),
    onSuccess: onDecided,
    onSettled: () => Promise.all([client.invalidateQueries({ queryKey: call.queryKey }), client.invalidateQueries({ queryKey: botTurnsKey(bot) })]),
  })
  return (
    <AskCard
      label={`${name} needs you`}
      face={<Avatar user={me} agent={bot} name={name} kind="agent" size={28} />}
      at={call.at}
      title={
        <>
          <b className="font-semibold">{name}</b> needs you to do something
        </>
      }
    >
      <p className="text-sm break-words whitespace-pre-wrap">{plain(hands.text)}</p>
      {refusing ? (
        <Refuse
          label="I won’t"
          agent={name}
          disabled={answer.isPending}
          onRefuse={(reason) => answer.mutate({ approve: false, reason: reason || undefined })}
          onCancel={() => setRefusing(false)}
        />
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          {page && (
            <Button asChild size="sm">
              <Link to={`${here ? '' : `/rooms/${hands.room}`}?details=bot/${bot}/${page.id}&place=${hands.place}`}>Open {page.name}</Link>
            </Button>
          )}
          <Button size="sm" variant={page ? 'outline' : 'default'} disabled={answer.isPending} onClick={() => answer.mutate({ approve: true })}>
            Done
          </Button>
          <Button size="sm" variant="ghost" disabled={answer.isPending} onClick={() => setRefusing(true)}>
            I won’t
          </Button>
          <p title={`After that, ${name} no longer waits for you.`} className="ml-auto text-xs text-faint">
            Until {ends(call)}
          </p>
        </div>
      )}
      <FormError error={answer.error} />
    </AskCard>
  )
}

/** Something an agent wants to do outside of Ahoy, for its owner to decide. */
function ToDecide({ call, onDecided }: Props) {
  const me = useAuth().me?.user.id ?? ''
  const client = useQueryClient()
  const [refusing, setRefusing] = useState(false)
  const [always, setAlways] = useState(false)
  const decide = useMutation({
    mutationFn: (decision: Decision) => call.decide(decision),
    onSuccess: onDecided,
    // Also after a refusal of the server: it may have been decided elsewhere.
    onSettled: () => client.invalidateQueries({ queryKey: call.queryKey }),
  })
  const agent = call.agent.name
  const given = Object.entries(call.arguments)
  return (
    <AskCard
      label={`${agent} in ${call.where}`}
      face={<Avatar user={me} agent={call.agent.workspace_id} name={agent} kind="agent" size={28} />}
      at={call.at}
      title={
        <>
          <b className="font-semibold">{agent}</b> wants to <b className="font-semibold">{call.action}</b> in{' '}
          {call.room ? (
            <Link to={`/rooms/${call.room}`} className="hover:underline">
              {call.where}
            </Link>
          ) : (
            call.where
          )}
          {call.customer && ` for ${call.customer}`}
        </>
      }
    >
      {given.length > 0 && (
        <dl className="flex max-h-60 flex-wrap gap-x-4 gap-y-1 overflow-y-auto text-sm">
          {given.map(([name, value]) => (
            <div key={name} className={cn('flex min-w-0 gap-1.5', text(value).length > SHORT && 'basis-full')}>
              <dt className="shrink-0 text-muted-foreground">{plain(name)}</dt>
              <dd className="min-w-0 break-words whitespace-pre-wrap">{text(value)}</dd>
            </div>
          ))}
        </dl>
      )}
      {call.final && <p className="text-[13px] text-attention">It may not be possible to undo it.</p>}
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
              Don’t ask again to {call.action} in {call.where}
            </DontAskAgain>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" disabled={decide.isPending} onClick={() => decide.mutate({ approve: true, always: always || undefined })}>
              {decide.isPending ? call.waits ? 'Waiting for it…' : 'Approving…' : 'Approve'}
            </Button>
            <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => setRefusing(true)}>
              Don’t allow
            </Button>
            <p title="If you do not decide before, it is not done." className="ml-auto text-xs text-faint">
              Until {ends(call)}
            </p>
          </div>
        </>
      )}
      <FormError error={decide.error} />
    </AskCard>
  )
}

/** What agents of the caller ask to do about a message, under it. Only the caller sees it. */
export function AskedHere({ calls }: { calls: Asked[] }) {
  const [notes, setNotes] = useState<string[]>([])
  if (calls.length === 0 && notes.length === 0) return null
  return (
    <div data-no-hold className="my-1.5 max-w-[600px] space-y-1.5 select-text">
      {calls.map((c) => (
        <div key={c.id} className="rounded-lg border bg-card p-3">
          <p className="mb-2 text-xs text-faint">Only you see it</p>
          <CallAsk here call={c} onDecided={(note) => setNotes((now) => [...now, note])} />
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
