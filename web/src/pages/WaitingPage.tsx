import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Diff } from '@/components/context/Diff'
import { useDecide } from '@/components/context/hooks'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Button } from '@/components/ui/button'
import {
  actOnInbox,
  fetchContext,
  fetchInbox,
  fetchWaitingProposals,
  type InboxItem,
  type WaitingProposal,
} from '@/lib/api'
import { contextKeys, SECTIONS } from '@/lib/context'
import { inboxKeys } from '@/lib/inbox'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { nameOf } from '@/lib/rooms'
import { useNeedy } from '@/lib/waiting'

/** What needs the caller: agents that stopped, messages to them, and what agents propose for a context. */
export function WaitingPage() {
  const { can } = useAuth()
  const [notes, setNotes] = useState<string[]>([])
  const note = (text: string) => setNotes((now) => [text, ...now].slice(0, 5))
  const asks = can(Permission.WorkspaceRead)
  const messages = usePaged(
    inboxKeys.list('awaiting_approval', ''),
    (offset) => fetchInbox({ state: 'awaiting_approval', offset }),
    asks,
  )
  const proposals = usePaged(contextKeys.waiting, fetchWaitingProposals)
  const total = (q: typeof messages | typeof proposals) => q.data?.pages.at(-1)?.page.total ?? 0
  const settled = (!asks || messages.isSuccess) && proposals.isSuccess
  const { needy, settled: looked, error } = useNeedy()
  const none = settled && looked && needy.length === 0 && (!asks || total(messages) === 0) && total(proposals) === 0

  return (
    <div className="max-w-3xl space-y-8">
      <div className="space-y-1">
        <h1 className="text-2xl font-semibold">Waiting for you</h1>
        <p className="text-muted-foreground">What needs your decision to go on.</p>
      </div>
      {notes.length > 0 && (
        <ul aria-label="Decided" className="space-y-1 text-sm text-muted-foreground">
          {notes.map((n, i) => (
            <li key={i}>{n}</li>
          ))}
        </ul>
      )}
      {none && (
        <div className="rounded-xl border px-6 py-10 text-center">
          <p className="font-semibold">All caught up</p>
          <p className="text-sm text-muted-foreground">Nothing is waiting for your decision.</p>
        </div>
      )}
      {needy.length === 0 && <FormError error={error} />}
      {needy.length > 0 && (
        <section aria-label="Agents" className="space-y-3">
          <h2 className="text-xs font-semibold tracking-[.04em] text-faint uppercase">Your agents</h2>
          <ul className="divide-y rounded-xl border">
            {needy.map((a) => (
              <li key={a.id} className="flex items-center gap-3 px-4 py-3">
                <Avatar user={a.owner_id} name={a.name || a.handle} kind="agent" size={28} presence="waiting" />
                <p className="min-w-0 text-sm">
                  <Link to={`/agents/${a.id}`} className="font-semibold hover:underline">
                    {a.name || a.handle}
                  </Link>{' '}
                  needs you. Answer it{a.session?.tool ? ` in ${a.session.tool}` : ' in its own program'}.
                </p>
              </li>
            ))}
          </ul>
        </section>
      )}
      {asks && (total(messages) > 0 || messages.isError) && (
        <section aria-label="Messages" className="space-y-3">
          <h2 className="text-xs font-semibold tracking-[.04em] text-faint uppercase">Messages to your agents</h2>
          <PagedList query={messages} label="Messages to approve" empty="">
            {(item) => <Ask item={item} onDecided={note} />}
          </PagedList>
        </section>
      )}
      {(total(proposals) > 0 || proposals.isError) && (
        <section aria-label="Context" className="space-y-3">
          <h2 className="text-xs font-semibold tracking-[.04em] text-faint uppercase">Context of rooms</h2>
          <PagedList query={proposals} label="Proposals to approve" empty="">
            {(p) => <Proposal proposal={p} onDecided={note} />}
          </PagedList>
        </section>
      )}
    </div>
  )
}

function Ask({ item, onDecided }: { item: InboxItem; onDecided: (note: string) => void }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const { agent, room, message } = item
  const author = nameOf(message.author)
  const act = useMutation({
    mutationFn: (action: 'approve' | 'deny') => actOnInbox(item, action),
    onSuccess: (_, action) =>
      onDecided(`You ${action === 'approve' ? 'approved' : 'denied'} ${author}’s message to ${agent.name}.`),
    // Also after a refusal: the message has changed, or someone got there first.
    onSettled: () => client.invalidateQueries({ queryKey: inboxKeys.all }),
  })
  const place = room.kind === 'dm' ? `/dms/${room.id}` : `/rooms/${room.id}`

  return (
    <article aria-label={`From ${author}`} className="w-full min-w-0 space-y-3">
      <p className="text-xs text-faint">
        In your agent{' '}
        <Link to={`/agents/${agent.workspace_id}`} className="font-medium text-muted-foreground hover:underline">
          {agent.name}
        </Link>
      </p>
      <div className="flex items-center gap-2.5">
        <Avatar user={message.author.user_id} name={author} kind={message.author.kind} size={28} />
        <p className="text-sm">
          <b className="font-semibold">{author}</b> wants to write to <b className="font-semibold">{agent.name}</b>
          {' in '}
          <Link to={message.thread_id ? `${place}?thread=${message.thread_id}` : place} className="hover:underline">
            {room.kind === 'dm' ? 'a direct message' : `#${room.slug}`}
          </Link>
        </p>
      </div>
      <blockquote className="max-h-60 overflow-y-auto border-l-2 pl-3 text-sm break-words whitespace-pre-wrap">
        {message.body}
      </blockquote>
      <p className="text-sm text-muted-foreground">
        It asks because {agent.name} only wakes with your permission. You can change it in{' '}
        <Link to={`/agents/${agent.workspace_id}/settings`} className="text-link underline-offset-4 hover:underline">
          its settings
        </Link>
        .
      </p>
      {can(Permission.WorkspaceWrite) && (
        <div className="flex gap-2">
          <Button size="sm" disabled={act.isPending} onClick={() => act.mutate('approve')}>
            Approve
          </Button>
          <Button size="sm" variant="outline" disabled={act.isPending} onClick={() => act.mutate('deny')}>
            Deny
          </Button>
        </div>
      )}
      <FormError error={act.error} />
    </article>
  )
}

function Proposal({ proposal, onDecided }: { proposal: WaitingProposal; onDecided: (note: string) => void }) {
  const { can } = useAuth()
  const of = { kind: 'rooms' as const, id: proposal.room.id }
  const doc = useQuery({ queryKey: contextKeys.document(of), queryFn: () => fetchContext(of) })
  const current = doc.data?.sections.find((s) => s.section === proposal.section)
  const { title } = SECTIONS[proposal.section]
  const author = nameOf(proposal.author)
  const { approve, reject, busy, error } = useDecide(of, proposal, current, (approved) =>
    onDecided(
      `You ${approved ? 'approved' : 'rejected'} what ${author} proposed for ${title} in #${proposal.room.slug}.`,
    ),
  )
  const decides = can(Permission.ContextWrite) && !!doc.data?.actions.includes('decide')

  return (
    <article aria-label={`${title} in #${proposal.room.slug}`} className="w-full min-w-0 space-y-3">
      <p className="text-xs text-faint">
        In{' '}
        <Link to={`/rooms/${proposal.room.id}/context`} className="font-medium text-muted-foreground hover:underline">
          #{proposal.room.slug} · Context
        </Link>
      </p>
      <div className="flex items-center gap-2.5">
        <Avatar user={proposal.author.user_id} name={author} kind={proposal.author.kind} size={28} />
        <p className="text-sm">
          <b className="font-semibold">{author}</b> wants to change <b className="font-semibold">{title}</b>
        </p>
      </div>
      {current && <Diff label={`What it changes in ${title}`} from={current.body} to={proposal.body} />}
      {current && proposal.base_version < current.version && (
        <p className="text-sm text-muted-foreground">
          The section has changed since this was written. Approving would do this to its text of now.
        </p>
      )}
      {decides && current && (
        <div className="flex gap-2">
          <Button size="sm" disabled={busy} onClick={() => approve.mutate()}>
            Approve
          </Button>
          <ConfirmButton
            label="Reject"
            question="Throw away what it proposes?"
            disabled={busy}
            onConfirm={() => reject.mutate()}
          />
        </div>
      )}
      <FormError error={error ?? doc.error} />
    </article>
  )
}
