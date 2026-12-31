import type { EditorView } from '@codemirror/view'
import { useRef, useState } from 'react'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { DontAskAgain } from '@/components/DontAskAgain'
import { FormError } from '@/components/Field'
import { Files } from '@/components/Files'
import { Markdown } from '@/components/Markdown'
import { Preview, PreviewButton } from '@/components/Preview'
import { TextBox } from '@/components/TextBox'
import { Refuse } from '@/components/Refuse'
import { Button } from '@/components/ui/button'
import { useTeamAgents } from '@/lib/agents'
import type { Draft } from '@/lib/api'
import { goesTo, useDraft } from '@/lib/drafts'
import { draftFileUrl, useFilePolicy } from '@/lib/files'
import { Permission } from '@/lib/permissions'
import { usePreview } from '@/lib/preview'
import { nameOf } from '@/lib/rooms'
import { cn } from '@/lib/utils'

const MAX = 16_000 // characters, as the server counts them

interface Props {
  draft: Draft
  /** Inside of a card that says already whose it is: one reads it, and writes in it only to change it. */
  brief?: boolean
  onDone?: (sent: boolean) => void
}

/** What one of the caller's agents wrote, before anyone else sees it. */
export function DraftCard(props: Props) {
  return props.draft.state === 'asked' ? <Asked draft={props.draft} /> : <Ready {...props} />
}

function Asked({ draft }: { draft: Draft }) {
  const agent = useTeamAgents().data?.find((a) => a.id === draft.agent.workspace_id)
  const { drop } = useDraft(draft)
  const name = nameOf(draft.agent)
  let text = `${name} is preparing an answer…`
  if (agent?.paused) text = `${name} is paused. It will prepare the answer when you resume it.`
  else if (agent && !agent.session?.online) text = `${name} is offline. It will prepare the answer when you connect it.`
  return (
    <div className="my-1.5 flex max-w-[600px] flex-wrap items-center gap-2 text-[13px] text-muted-foreground">
      <DraftAvatar draft={draft} />
      <p role="status" className="min-w-0">
        {text}
      </p>
      <Button variant="ghost" size="sm" disabled={drop.isPending} onClick={() => drop.mutate(undefined)}>
        Cancel
      </Button>
      <FormError error={drop.error} />
    </div>
  )
}

function DraftAvatar({ draft }: { draft: Draft }) {
  const me = useAuth().me?.user.id ?? ''
  return <Avatar user={me} agent={draft.agent.workspace_id} name={nameOf(draft.agent)} kind="agent" size={18} />
}

function Ready({ draft, brief, onDone }: Props) {
  const { can } = useAuth()
  const { text: kept, keep, send, drop } = useDraft(draft)
  const [text, setText] = useState(kept)
  const [refusing, setRefusing] = useState(false)
  // What was changed before is there to go on with it.
  const [editing, setEditing] = useState(!brief || kept !== draft.body)
  const [always, setAlways] = useState(false)
  const preview = usePreview(text)
  const input = useRef<EditorView>(null)
  const name = nameOf(draft.agent)
  const body = text.trim()
  const busy = send.isPending || drop.isPending
  const files = draft.files ?? []
  const refused = useFilePolicy().data?.agents === 'none' && files.length > 0 && draft.origin !== 'asked'
  const fits = (body.length > 0 || files.length > 0) && [...body].length <= MAX
  // Sending was cut short: what was decided then is what goes.
  const decided = draft.state === 'sending'
  // Files, and what goes outside of the server, are asked about each time.
  const lasting = draft.origin === 'review' && !draft.to_outside && !decided
  // One's own answer may go to the team or to who is outside.
  const choice = draft.origin === 'asked' && !!draft.outside && !decided && can(Permission.TeamRead)

  const mayWrite = can(Permission.MessageSend)
  const refuse = !decided && (
    <Button
      variant="ghost"
      size="sm"
      disabled={busy}
      onClick={() => (draft.origin === 'asked' ? drop.mutate(undefined, { onSuccess: () => onDone?.(false) }) : setRefusing(true))}
    >
      {draft.origin === 'asked' ? 'Discard' : 'Don’t send'}
    </Button>
  )
  const accept = !refused && (
    <>
      <Button
        size="sm"
        variant={choice ? 'outline' : undefined}
        disabled={busy || !fits}
        onClick={() => send.mutate({ body, always: lasting && always }, { onSuccess: () => onDone?.(true) })}
      >
        {draft.to_outside ? `Send to ${goesTo(draft)}` : choice ? 'Send to your team' : 'Send'}
      </Button>
      {choice && (
        <Button size="sm" disabled={busy || !fits} onClick={() => send.mutate({ body, outside: true }, { onSuccess: () => onDone?.(true) })}>
          Send to {draft.outside}
        </Button>
      )}
    </>
  )
  const note = <p className={cn('min-w-0 text-xs text-faint', !brief && 'flex-1')}>{noteOf(draft, refused)}</p>

  return (
    <div
      role="group"
      aria-label={`Draft of ${name}`}
      className={brief ? 'space-y-2.5' : 'my-1.5 max-w-[600px] overflow-hidden rounded-lg border bg-card'}
    >
      {!brief && (
        <p className="flex items-center gap-2 border-b px-3 py-2 text-[13px] text-muted-foreground">
          <DraftAvatar draft={draft} />
          <span className={cn('min-w-0', draft.origin !== 'file' && 'truncate')}>
            {draft.origin === 'file' ? (
              <>
                <b className="font-medium text-foreground">{name}</b> wants to send {files.length === 1 ? 'a file' : `${files.length} files`} to{' '}
                {goesTo(draft)}
              </>
            ) : (
              draft.to_outside || !draft.message ? `Draft of ${name} for ${goesTo(draft)}` : `Draft of ${name}`
            )}
          </span>
          <span className="ml-auto shrink-0 text-xs text-faint">Only you see it</span>
        </p>
      )}
      {!editing && text.trim() && <Markdown text={text.trim()} className="max-h-60 overflow-y-auto text-sm finger:text-base" />}
      {editing && (
        <div className={brief && !preview.on ? 'rounded-md border' : undefined}>
          <TextBox
            ref={input}
            aria-label={draft.origin === 'file' ? 'Text' : 'Answer'}
            placeholder={files.length > 0 ? 'Without text' : undefined}
            hidden={preview.on}
            className="max-h-80 w-full text-[15px] leading-[22px] finger:leading-[1.35] focus-within:inset-ring-2 focus-within:inset-ring-ring/50 [&_.cm-content]:px-3! [&_.cm-content]:py-2.5!"
            value={text}
            readOnly={decided || busy || !can(Permission.MessageSend)}
            onWrite={(next) => {
              setText(next)
              keep(next)
            }}
          />
        </div>
      )}
      {editing && preview.on && <Preview text={text} className="max-h-80 px-3 py-2.5" />}
      {files.length > 0 && (
        <div className={brief ? undefined : 'px-3 pb-2'}>
          <Files files={files} url={(id) => draftFileUrl(draft.id, id)} />
        </div>
      )}
      {mayWrite && refusing && (
        <div className={brief ? undefined : 'border-t p-2'}>
          <Refuse
            label="Don’t send"
            agent={name}
            disabled={busy}
            onRefuse={(why) => drop.mutate(why, { onSuccess: () => onDone?.(false) })}
            onCancel={() => setRefusing(false)}
          />
        </div>
      )}
      {mayWrite && !refusing && lasting && (
        <div className={brief ? undefined : 'border-t px-3 pt-2'}>
          <DontAskAgain checked={always} disabled={busy} onChange={setAlways}>
            Don’t ask again {draft.room.kind === 'dm' ? 'in this conversation' : `in #${draft.room.slug}`}
          </DontAskAgain>
        </div>
      )}
      {mayWrite && !refusing && (
        <div className={cn('flex flex-wrap items-center gap-1.5', !brief && 'justify-end p-2 pl-3', !brief && !lasting && 'border-t')}>
          {brief ? (
            <>
              {accept}
              {editing ? (
                <PreviewButton preview={preview} input={input} />
              ) : (
                !decided && (
                  <Button variant="outline" size="sm" disabled={busy} onClick={() => setEditing(true)}>
                    Edit
                  </Button>
                )
              )}
              {refuse}
            </>
          ) : (
            <>
              {note}
              <PreviewButton preview={preview} input={input} />
              {refuse}
              {accept}
            </>
          )}
        </div>
      )}
      {brief && note}
      <FormError error={send.error ?? drop.error} />
    </div>
  )
}

function noteOf({ state, origin, agent, files = [] }: Draft, refused: boolean): string {
  const name = nameOf(agent)
  if (refused) return 'Agents cannot send files in this server.'
  if (state === 'sending') return 'It was not finished sending.'
  if (origin === 'asked') return `Sent as you, with ${name}.`
  if (origin === 'review') return `Sent as ${name}, reviewed by you.`
  return `Sent as ${name}. You approve only ${files.length === 1 ? 'this file' : 'these files'}.`
}
