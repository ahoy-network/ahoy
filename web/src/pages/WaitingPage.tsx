import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Diff } from '@/components/context/Diff'
import { useDecide } from '@/components/context/hooks'
import { DraftCard } from '@/components/conversation/DraftCard'
import { ConnectorAsk } from '@/components/ConnectorCalls'
import { CopyLink } from '@/components/CopyLink'
import { FormError } from '@/components/Field'
import { Files } from '@/components/Files'
import { Page } from '@/components/Page'
import { PagedList } from '@/components/PagedList'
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
  type WaitingProposal,
} from '@/lib/api'
import { contextKeys, SECTIONS } from '@/lib/context'
import { goesTo, isReady, useDrafts } from '@/lib/drafts'
import { inboxKeys } from '@/lib/inbox'
import { deliveryText, linkOf, useProposed, useRefreshInvitations } from '@/lib/invitations'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'
import { nameOf } from '@/lib/rooms'
import { useMembers } from '@/lib/servers'
import { useConnectorCalls, useNeedy } from '@/lib/waiting'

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
  const drafts = useDrafts()
  const calls = useConnectorCalls()
  const ready = drafts.data?.filter(isReady) ?? []
  const answers = ready.filter((d) => d.origin !== 'file')
  const files = ready.filter((d) => d.origin === 'file')
  const settled = (!asks || messages.isSuccess) && proposals.isSuccess && drafts.isSuccess && calls.isSuccess
  const { needy, settled: looked, error } = useNeedy()
  const invited = useProposed()
  const [approved, setApproved] = useState<IssuedServerInvitation[]>([])
  const none = settled && looked && invited.settled && invited.data.length === 0 && needy.length === 0 && ready.length === 0 && calls.data?.length === 0 && (!asks || total(messages) === 0) && total(proposals) === 0

  return (
    <Page title="Waiting for you" about="What needs your decision to go on.">
      <div className="space-y-8">
        {notes.length > 0 && (
          <ul aria-label="Decided" className="space-y-1 text-[13px] text-muted-foreground">
            {notes.map((n, i) => (
              <li key={i}>{n}</li>
            ))}
          </ul>
        )}
        {approved.map((i) => {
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
        {none && (
          <div>
            <p className="font-semibold">All caught up</p>
            <p className="text-muted-foreground">Nothing is waiting for your decision.</p>
          </div>
        )}
        {needy.length === 0 && <FormError error={error} />}
        <FormError error={invited.error} />
        {invited.data.length > 0 && (
          <section aria-label="People to invite" className="space-y-3">
            <h2 className="font-semibold">People to invite</h2>
            <ul className="divide-y rounded-lg border">
              {invited.data.map((i) => (
                <li key={i.id} className="px-4 py-3">
                  <ToInvite
                    invitation={i}
                    onDecided={(made, yes) => {
                      note(`You ${yes ? 'invited' : 'declined to invite'} ${i.email}.`)
                      if (yes) setApproved((now) => [made, ...now])
                    }}
                  />
                </li>
              ))}
            </ul>
          </section>
        )}
        <FormError error={drafts.error} />
        {answers.length > 0 && (
          <section aria-label="Messages to send" className="space-y-3">
            <h2 className="font-semibold">Messages to send</h2>
            <ul className="divide-y rounded-lg border">
              {answers.map((d) => (
                <li key={d.id} className="px-4 py-3">
                  <Answer draft={d} onDecided={note} />
                </li>
              ))}
            </ul>
          </section>
        )}
        <FormError error={calls.error} />
        {!!calls.data?.length && (
          <section aria-label="Connectors" className="space-y-3">
            <h2 className="font-semibold">What your agents want to do</h2>
            <ul className="divide-y rounded-lg border">
              {calls.data.map((c) => (
                <li key={c.id} className="px-4 py-3">
                  <ConnectorAsk call={c} onDecided={note} />
                </li>
              ))}
            </ul>
          </section>
        )}
        {files.length > 0 && (
          <section aria-label="Files" className="space-y-3">
            <h2 className="font-semibold">Files your agents want to send</h2>
            <ul className="divide-y rounded-lg border">
              {files.map((d) => (
                <li key={d.id} className="px-4 py-3">
                  <Answer draft={d} onDecided={note} />
                </li>
              ))}
            </ul>
          </section>
        )}
        {needy.length > 0 && (
          <section aria-label="Agents" className="space-y-3">
            <h2 className="font-semibold">Your agents</h2>
            <ul className="divide-y rounded-lg border">
              {needy.map((a) => (
                <li key={a.id} className="flex items-center gap-3 px-4 py-3">
                  <Avatar user={a.owner_id} agent={a.id} name={a.name || a.handle} kind="agent" size={28} presence="waiting" />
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
            <h2 className="font-semibold">Messages to your agents</h2>
            <PagedList query={messages} label="Messages to approve" empty="">
              {(item) => <Ask item={item} onDecided={note} />}
            </PagedList>
          </section>
        )}
        {(total(proposals) > 0 || proposals.isError) && (
          <section aria-label="Context" className="space-y-3">
            <h2 className="font-semibold">Context of channels</h2>
            <PagedList query={proposals} label="Proposals to approve" empty="">
              {(p) => <Proposal proposal={p} onDecided={note} />}
            </PagedList>
          </section>
        )}
      </div>
    </Page>
  )
}

function ToInvite({
  invitation: i,
  onDecided,
}: {
  invitation: ServerInvitation
  onDecided: (made: IssuedServerInvitation, yes: boolean) => void
}) {
  const refresh = useRefreshInvitations()
  const author = useMembers().data?.find((m) => m.user_id === i.invited_by)?.name ?? 'Someone'
  const decide = useMutation({
    mutationFn: (yes: boolean) => decideInvitation(i.id, yes),
    onSuccess: onDecided,
    // Also after a refusal: someone may have got there first.
    onSettled: refresh,
  })
  return (
    <article aria-label={`Invite ${i.email}`} className="space-y-3">
      <div className="flex items-center gap-2.5">
        <Avatar user={i.invited_by} name={author} size={28} />
        <p className="min-w-0 text-sm break-words">
          <b className="font-semibold">{author}</b> wants to invite <b className="font-semibold">{i.email}</b> to the server
        </p>
      </div>
      {i.note && <blockquote className="border-l-2 pl-3 text-sm break-words whitespace-pre-wrap">{i.note}</blockquote>}
      <div className="flex gap-2">
        <Button size="sm" disabled={decide.isPending} onClick={() => decide.mutate(true)}>
          Invite
        </Button>
        <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => decide.mutate(false)}>
          Decline
        </Button>
      </div>
      <FormError error={decide.error} />
    </article>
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
        <Avatar user={message.author.user_id} agent={message.author.workspace_id} name={author} kind={message.author.kind} size={28} />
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
        <Files files={message.files} />
      </blockquote>
      <p className="text-sm text-muted-foreground">
        It asks because {agent.name} only answers whoever you approve. You can change it in{' '}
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
            Don’t allow
          </Button>
        </div>
      )}
      <FormError error={act.error} />
    </article>
  )
}

function Answer({ draft, onDecided }: { draft: Draft; onDecided: (note: string) => void }) {
  const { room, message, agent } = draft
  const place = room.kind === 'dm' ? `/dms/${room.id}` : `/rooms/${room.id}`
  const path = draft.thread_id ? `${place}?thread=${draft.thread_id}` : place
  const file = draft.origin === 'file'
  const what = file ? `what ${nameOf(agent)} wanted for ${goesTo(draft)}` : message ? `the answer to ${nameOf(message.author)}` : `the message for ${goesTo(draft)}`
  const card = <DraftCard draft={draft} onDone={(sent) => onDecided(`You ${sent ? 'sent' : draft.origin === 'asked' ? 'discarded' : 'did not send'} ${what}.`)} />
  if (!message) {
    return (
      <article aria-label={`${file ? 'Files' : 'Message'} of ${nameOf(agent)}`} className="w-full min-w-0 space-y-2">
        {card}
        <Link to={path} className="text-[13px] text-link underline-offset-4 hover:underline">
          See the conversation
        </Link>
      </article>
    )
  }
  const author = nameOf(message.author)
  return (
    <article aria-label={`Answer to ${author}`} className="w-full min-w-0 space-y-2">
      <div className="flex items-center gap-2.5">
        <Avatar user={message.author.user_id} agent={message.author.workspace_id} name={author} kind={message.author.kind} size={28} />
        <p className="text-sm">
          <b className="font-semibold">{author}</b> wrote to{' '}
          {draft.origin === 'asked' ? 'you' : <b className="font-semibold">{nameOf(agent)}</b>}
          {' in '}
          <Link to={path} className="hover:underline">
            {room.kind === 'dm' ? 'a direct message' : `#${room.slug}`}
          </Link>
        </p>
      </div>
      <blockquote className="max-h-60 overflow-y-auto border-l-2 pl-3 text-sm break-words whitespace-pre-wrap">
        {message.body}
        <Files files={message.files} />
      </blockquote>
      {card}
    </article>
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
        <Avatar user={proposal.author.user_id} agent={proposal.author.workspace_id} name={author} kind={proposal.author.kind} size={28} />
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
            label="Don’t allow"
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
