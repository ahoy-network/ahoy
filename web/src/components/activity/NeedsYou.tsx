import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AskCard } from '@/components/AskCard'
import { Avatar } from '@/components/Avatar'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ConnectorAsk } from '@/components/ConnectorCalls'
import { Diff } from '@/components/context/Diff'
import { useDecide } from '@/components/context/hooks'
import { DraftCard } from '@/components/conversation/DraftCard'
import { CopyLink } from '@/components/CopyLink'
import { FormError } from '@/components/Field'
import { Files } from '@/components/Files'
import { Button } from '@/components/ui/button'
import {
  actOnInbox,
  decideInvitation,
  fetchContext,
  fetchInbox,
  fetchWaitingProposals,
  type Draft,
  type InboxItem,
  type IssuedServerInvitation,
  type ServerInvitation,
  type TeamAgent,
  type WaitingProposal,
} from '@/lib/api'
import { contextKeys, SECTIONS } from '@/lib/context'
import { goesTo, isReady, useDrafts } from '@/lib/drafts'
import { inboxKeys } from '@/lib/inbox'
import { deliveryText, linkOf, useProposed, useRefreshInvitations } from '@/lib/invitations'
import { plain } from '@/lib/markdown'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { nameOf } from '@/lib/rooms'
import { useMembers } from '@/lib/servers'
import { useConnectorCalls, useNeedy } from '@/lib/waiting'

const FEW = 3 // how many are shown over the rest of the activity

interface Props {
  /** Every one, and says so when there is none. */
  all: boolean
  /** What was decided here. */
  notes: string[]
  onNote: (text: string) => void
  /** The invitations approved here, with their links. */
  invited: IssuedServerInvitation[]
  onInvited: (made: IssuedServerInvitation) => void
}

/** What waits for the caller's decision, from the oldest: a new one moves none of the others. */
export function NeedsYou({ all, notes, onNote, invited, onInvited }: Props) {
  const { can } = useAuth()
  const asks = can(Permission.WorkspaceRead)
  const messages = usePaged(inboxKeys.list('awaiting_approval', ''), (offset) => fetchInbox({ state: 'awaiting_approval', offset }), asks)
  const proposals = usePaged(contextKeys.waiting, fetchWaitingProposals)
  const drafts = useDrafts()
  const calls = useConnectorCalls()
  const people = useProposed()
  const agents = useNeedy()
  const settled = (!asks || messages.isSuccess) && proposals.isSuccess && drafts.isSuccess && calls.isSuccess && agents.settled && people.settled
  const errors = [agents.error, people.error, drafts.error, calls.error, messages.error, proposals.error].filter((e) => !!e)

  const cards: { id: string; at: string; card: ReactNode }[] = [
    // Nobody knows since when, and it cannot go on.
    ...agents.needy.map((a) => ({ id: a.id, at: '', card: <Stopped agent={a} /> })),
    ...people.data.map((i) => ({
      id: i.id,
      at: i.created_at,
      card: (
        <ToInvite
          invitation={i}
          onDecided={(made, yes) => {
            onNote(`You ${yes ? 'invited' : 'declined to invite'} ${i.email}.`)
            if (yes) onInvited(made)
          }}
        />
      ),
    })),
    ...(drafts.data ?? []).filter(isReady).map((d) => ({ id: d.id, at: d.created_at, card: <Answer draft={d} onDecided={onNote} /> })),
    ...(calls.data ?? []).map((c) => ({ id: c.id, at: c.created_at, card: <ConnectorAsk call={c} onDecided={onNote} /> })),
    ...(messages.data?.pages ?? []).flatMap((p) => p.items).map((i) => ({ id: i.id, at: i.created_at, card: <ToAgent item={i} onDecided={onNote} /> })),
    ...(proposals.data?.pages ?? []).flatMap((p) => p.items).map((p) => ({ id: p.id, at: p.created_at, card: <Proposal proposal={p} onDecided={onNote} /> })),
  ].sort((a, b) => a.at.localeCompare(b.at))
  const shown = all ? cards : cards.slice(0, FEW)
  const more = [messages, proposals].filter((q) => q.hasNextPage)
  const none = settled && cards.length === 0

  if (!all && cards.length + notes.length + invited.length + errors.length === 0) return null
  return (
    <section aria-label="Needs you" className="space-y-3 px-5 pt-5">
      {!all && cards.length > 0 && <h2 className="text-[13px] font-medium text-faint">Needs you</h2>}
      {notes.length > 0 && (
        <ul aria-label="Decided" className="space-y-1 text-[13px] text-muted-foreground">
          {notes.map((n, i) => (
            <li key={i}>{n}</li>
          ))}
        </ul>
      )}
      {invited.map((i) => {
        const url = linkOf(i)
        return (
          <div key={i.id} role="status" className="space-y-2 rounded-lg border bg-muted p-4 text-sm">
            <p>
              <strong>{i.email}: </strong>
              {deliveryText(i)}
            </p>
            {url && <CopyLink url={url} label={`Link for ${i.email}`} />}
          </div>
        )
      })}
      {errors.map((e, i) => (
        <FormError key={i} error={e} />
      ))}
      {all && !settled && errors.length === 0 && cards.length === 0 && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {all && none && (
        <div>
          <p className="font-semibold">All caught up</p>
          <p className="text-muted-foreground">Nothing is waiting for your decision.</p>
        </div>
      )}
      {shown.length > 0 && (
        <ul aria-label="To decide" className="space-y-2">
          {shown.map(({ id, card }) => (
            <li key={id} className="rounded-lg border bg-card p-3">
              {card}
            </li>
          ))}
        </ul>
      )}
      {cards.length > shown.length && (
        <Link to="?show=needs" replace className="inline-block text-[13px] font-medium text-link underline-offset-4 hover:underline">
          {cards.length - shown.length} more
        </Link>
      )}
      {all && more.length > 0 && (
        <Button
          variant="outline"
          size="sm"
          disabled={more.some((q) => q.isFetchingNextPage)}
          onClick={() => more.forEach((q) => void q.fetchNextPage())}
        >
          Load more
        </Button>
      )}
    </section>
  )
}

const strong = 'font-semibold'

function Stopped({ agent: a }: { agent: TeamAgent }) {
  const name = a.name || a.handle
  return (
    <AskCard
      label={`${name} stopped`}
      face={<Avatar user={a.owner_id} agent={a.id} name={name} kind="agent" size={28} presence="waiting" />}
      title={
        <>
          <Link to={`/agents/${a.id}`} className="font-semibold hover:underline">
            {name}
          </Link>{' '}
          needs you. Answer it{a.session?.tool ? ` in ${a.session.tool}` : ' in its own program'}.
        </>
      }
    />
  )
}

function ToInvite({ invitation: i, onDecided }: { invitation: ServerInvitation; onDecided: (made: IssuedServerInvitation, yes: boolean) => void }) {
  const refresh = useRefreshInvitations()
  const author = useMembers().data?.find((m) => m.user_id === i.invited_by)?.name ?? 'Someone'
  const decide = useMutation({
    mutationFn: (yes: boolean) => decideInvitation(i.id, yes),
    onSuccess: onDecided,
    // Also after a refusal: someone may have got there first.
    onSettled: refresh,
  })
  return (
    <AskCard
      label={`Invite ${i.email}`}
      face={<Avatar user={i.invited_by} name={author} size={28} />}
      at={i.created_at}
      title={
        <>
          <b className={strong}>{author}</b> wants to invite <b className={strong}>{i.email}</b> to the server
        </>
      }
    >
      {i.note && <p className="text-sm break-words whitespace-pre-wrap text-muted-foreground">{i.note}</p>}
      <div className="flex gap-2">
        <Button size="sm" disabled={decide.isPending} onClick={() => decide.mutate(true)}>
          Invite
        </Button>
        <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => decide.mutate(false)}>
          Decline
        </Button>
      </div>
      <FormError error={decide.error} />
    </AskCard>
  )
}

/** What someone wants to say to an agent of the caller. */
function ToAgent({ item, onDecided }: { item: InboxItem; onDecided: (note: string) => void }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const { agent, room, message } = item
  const author = nameOf(message.author)
  const act = useMutation({
    mutationFn: (action: 'approve' | 'deny') => actOnInbox(item, action),
    onSuccess: (_, action) => onDecided(`You ${action === 'approve' ? 'approved' : 'denied'} ${author}’s message to ${agent.name}.`),
    // Also after a refusal: the message has changed, or someone got there first.
    onSettled: () => client.invalidateQueries({ queryKey: inboxKeys.all }),
  })
  const place = room.kind === 'dm' ? `/dms/${room.id}` : `/rooms/${room.id}`

  return (
    <AskCard
      label={`From ${author}`}
      face={<Avatar user={message.author.user_id} agent={message.author.workspace_id} name={author} kind={message.author.kind} size={28} />}
      at={message.created_at}
      title={
        <>
          <b className={strong}>{author}</b> wants to write to{' '}
          <Link to={`/agents/${agent.workspace_id}`} className="font-semibold hover:underline">
            {agent.name}
          </Link>
          {' in '}
          <Link to={message.thread_id ? `${place}?thread=${message.thread_id}` : place} className="hover:underline">
            {room.kind === 'dm' ? 'a direct message' : `#${room.slug}`}
          </Link>
        </>
      }
    >
      <blockquote className="max-h-60 overflow-y-auto text-sm break-words whitespace-pre-wrap text-muted-foreground">
        {message.body}
        <Files files={message.files} />
      </blockquote>
      {can(Permission.WorkspaceWrite) && (
        <div className="flex gap-2">
          <Button size="sm" disabled={act.isPending} onClick={() => act.mutate('approve')}>
            Approve
          </Button>
          <Button size="sm" variant="outline" disabled={act.isPending} onClick={() => act.mutate('deny')}>
            Don’t allow
          </Button>
        </div>
      )}
      <p className="text-xs text-faint">
        It asks because {agent.name} only answers whoever you approve. You can change it in{' '}
        <Link to={`/agents/${agent.workspace_id}/settings`} className="text-link underline-offset-4 hover:underline">
          its settings
        </Link>
        .
      </p>
      <FormError error={act.error} />
    </AskCard>
  )
}

/** What an agent of the caller wrote, to be sent. */
function Answer({ draft, onDecided }: { draft: Draft; onDecided: (note: string) => void }) {
  const me = useAuth().me?.user.id ?? ''
  const { room, message, agent, origin, files = [] } = draft
  const place = room.kind === 'dm' ? `/dms/${room.id}` : `/rooms/${room.id}`
  const name = nameOf(agent)
  const asked = message && nameOf(message.author)
  const what = origin === 'file' ? `what ${name} wanted for ${goesTo(draft)}` : asked ? `the answer to ${asked}` : `the message for ${goesTo(draft)}`
  const says =
    origin === 'file'
      ? `wants to send ${files.length === 1 ? 'a file' : `${files.length} files`} to`
      : origin === 'asked'
        ? 'prepared your answer for'
        : `wrote ${message ? 'an answer' : 'a message'} for`

  return (
    <AskCard
      label={asked ? `Answer to ${asked}` : `${origin === 'file' ? 'Files' : 'Message'} of ${name}`}
      face={<Avatar user={me} agent={agent.workspace_id} name={name} kind="agent" size={28} />}
      at={draft.created_at}
      title={
        <>
          <b className={strong}>{name}</b> {says}{' '}
          <Link to={draft.thread_id ? `${place}?thread=${draft.thread_id}` : place} className="font-semibold hover:underline">
            {origin === 'asked' && asked && room.kind === 'dm' ? asked : goesTo(draft)}
          </Link>
        </>
      }
    >
      {message && (
        <p className="line-clamp-2 border-l-2 pl-2.5 text-[13px] break-words text-muted-foreground">
          <b className="font-medium">{asked}</b>: {plain(message.body) || 'Sent a file'}
        </p>
      )}
      <DraftCard draft={draft} brief onDone={(sent) => onDecided(`You ${sent ? 'sent' : origin === 'asked' ? 'discarded' : 'did not send'} ${what}.`)} />
    </AskCard>
  )
}

function Proposal({ proposal, onDecided }: { proposal: WaitingProposal; onDecided: (note: string) => void }) {
  const { can } = useAuth()
  const of = proposal.room
  const doc = useQuery({ queryKey: contextKeys.document(of), queryFn: () => fetchContext(of) })
  const current = doc.data?.sections.find((s) => s.section === proposal.section)
  const { title } = SECTIONS[proposal.section]
  const author = nameOf(proposal.author)
  const { approve, reject, busy, error } = useDecide(of, proposal, current, (approved) =>
    onDecided(`You ${approved ? 'approved' : 'rejected'} what ${author} proposed for ${title} in #${of.slug}.`),
  )
  const decides = can(Permission.ContextWrite) && !!doc.data?.actions.includes('decide')

  return (
    <AskCard
      label={`${title} in #${of.slug}`}
      face={<Avatar user={proposal.author.user_id} agent={proposal.author.workspace_id} name={author} kind={proposal.author.kind} size={28} />}
      at={proposal.created_at}
      title={
        <>
          <b className={strong}>{author}</b> wants to change <b className={strong}>{title}</b> in{' '}
          <Link to={`/rooms/${of.id}/context`} className="hover:underline">
            #{of.slug} · Context
          </Link>
        </>
      }
    >
      {current && <Diff label={`What it changes in ${title}`} from={current.body} to={proposal.body} />}
      {current && proposal.base_version < current.version && (
        <p className="text-sm text-muted-foreground">The section has changed since this was written. Approving would do this to its text of now.</p>
      )}
      {decides && current && (
        <div className="flex gap-2">
          <Button size="sm" disabled={busy} onClick={() => approve.mutate()}>
            Approve
          </Button>
          <ConfirmButton label="Don’t allow" question="Throw away what it proposes?" disabled={busy} onConfirm={() => reject.mutate()} />
        </div>
      )}
      <FormError error={error ?? doc.error} />
    </AskCard>
  )
}
