import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot } from 'lucide-react'
import { Link, useSearchParams } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import {
  actOnInbox,
  fetchEveryWorkspace,
  fetchInbox,
  type InboxAction,
  type InboxItem,
  type InboxState,
} from '@/lib/api'
import { holdText, inboxKeys } from '@/lib/inbox'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { nameOf } from '@/lib/rooms'

const STATES: { state: InboxState; label: string; empty: string }[] = [
  { state: 'awaiting_approval', label: 'Waiting for you', empty: 'Nothing is waiting for your approval.' },
  { state: 'pending', label: 'Pending', empty: 'Your agents have nothing pending.' },
  { state: 'acked', label: 'Done', empty: 'Nothing is done yet.' },
  { state: 'denied', label: 'Denied', empty: 'You have not denied anything.' },
]

const ACTIONS: Record<InboxAction, string> = { approve: 'Approve', deny: 'Deny', ack: 'Mark as done' }

const when = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** What the caller's agents were sent, and what waits for their approval. */
export function InboxPage() {
  const [params, setParams] = useSearchParams()
  const shown = STATES.find((s) => s.state === params.get('state')) ?? STATES[0]!
  const agent = params.get('agent') ?? ''
  const agents = useQuery({ queryKey: ['workspaces', 'all'], queryFn: fetchEveryWorkspace })
  const items = usePaged(inboxKeys.list(shown.state, agent), (offset) =>
    fetchInbox({ state: shown.state, agent, offset }),
  )
  const show = (state: InboxState, of: string) =>
    setParams({ state, ...(of ? { agent: of } : {}) }, { replace: true })

  return (
    <div className="max-w-3xl space-y-6">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold">Inbox</h1>
        <p className="text-muted-foreground">What your agents were sent. Choose who may wake each one in Workspaces.</p>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div role="group" aria-label="Show" className="flex flex-wrap gap-1">
          {STATES.map(({ state, label }) => (
            <Button
              key={state}
              size="sm"
              variant={state === shown.state ? 'secondary' : 'ghost'}
              aria-pressed={state === shown.state}
              onClick={() => show(state, agent)}
            >
              {label}
            </Button>
          ))}
        </div>
        <Select aria-label="Agent" value={agent} onChange={(e) => show(shown.state, e.target.value)}>
          <option value="">All my agents</option>
          {agents.data?.map((w) => (
            <option key={w.id} value={w.id}>
              {w.name}
            </option>
          ))}
        </Select>
      </div>
      <PagedList query={items} label={shown.label} empty={shown.empty}>
        {(item) => <Entry item={item} />}
      </PagedList>
    </div>
  )
}

/** Where the message is, in its thread when it has one. */
function placeOf({ room, message }: InboxItem): string {
  const path = `/${room.kind === 'dm' ? 'dms' : 'rooms'}/${room.id}`
  return message.thread_id ? `${path}?thread=${message.thread_id}` : path
}

function Entry({ item }: { item: InboxItem }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const { agent, room, message } = item
  const act = useMutation({
    mutationFn: (action: InboxAction) => actOnInbox(item, action),
    // Also after a refusal: the message has changed, or someone got there first.
    onSettled: () => client.invalidateQueries({ queryKey: inboxKeys.all }),
  })
  const at = new Date(message.created_at)

  return (
    <article aria-label={`From ${nameOf(message.author)}`} className="w-full min-w-0 space-y-2">
      <p className="flex flex-wrap items-center gap-x-2 text-sm">
        {message.author.kind === 'agent' && (
          <Bot className="size-4 shrink-0 text-muted-foreground" aria-label="Agent" role="img" />
        )}
        <span className="font-semibold">{nameOf(message.author)}</span>
        <span className="text-muted-foreground">
          to {nameOf(agent)} in{' '}
          <Link to={placeOf(item)} className="font-medium text-foreground underline-offset-4 hover:underline">
            {room.kind === 'dm' ? 'a direct message' : `#${room.slug}`}
          </Link>
        </span>
        <time dateTime={message.created_at} className="text-xs text-muted-foreground">
          {when.format(at)}
        </time>
      </p>
      <p className="max-h-60 overflow-y-auto text-sm break-words whitespace-pre-wrap">{message.body}</p>
      {item.state === 'pending' && item.hold && (
        <p className="text-sm text-muted-foreground">{holdText[item.hold]}.</p>
      )}
      {can(Permission.WorkspaceWrite) && item.actions.length > 0 && (
        <div className="flex gap-2">
          {item.actions.map((action) => (
            <Button
              key={action}
              size="sm"
              variant={action === 'approve' ? 'default' : 'outline'}
              disabled={act.isPending}
              onClick={() => act.mutate(action)}
            >
              {ACTIONS[action]}
            </Button>
          ))}
        </div>
      )}
      <FormError error={act.error} />
    </article>
  )
}
