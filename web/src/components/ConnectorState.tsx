import { useState } from 'react'

import type { NoticeSource } from '@/lib/api'
import { unlinked } from '@/lib/connectors'

const when = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** An app asks every few seconds, so after this it is not running. */
const GONE = 2 * 60_000

/** How a connector is: who added it, whether it is linked and whether it works. */
export function ConnectorState({ source }: { source: NoticeSource }) {
  return (
    <>
      <p className="text-[13px] text-muted-foreground">
        Added by {source.by || 'someone'} ·{' '}
        {source.last_used_at ? `last message ${when.format(new Date(source.last_used_at))}` : 'nothing sent yet'}
      </p>
      {unlinked(source) && <p className="text-[13px] text-attention">Not linked{source.pairing?.problem && `: ${source.pairing.problem}`}</p>}
      {source.pairing?.state === 'done' && <p className="text-[13px] text-muted-foreground">Linked{source.pairing.account && ` · ${source.pairing.account}`}</p>}
      {source.settings === 'attention' && <p className="text-[13px] text-attention">Its settings are missing something, or it cannot use them</p>}
      {source.kind === 'app' && <Sending source={source} />}
      {source.recipe && (
        <p className={source.recipe.needs_key ? 'text-[13px] text-attention' : 'text-[13px] text-muted-foreground'}>
          {source.recipe.needs_key
            ? 'It needs its signing key. Until then nothing gets in.'
            : source.seen_at
              ? `It works: ${source.name} last called ${when.format(new Date(source.seen_at))}`
              : `${source.name} has not called yet`}
        </p>
      )}
    </>
  )
}

/** Whether an app is there to take the answers. */
function Sending({ source }: { source: NoticeSource }) {
  const [now] = useState(() => Date.now())
  const seen = source.seen_at ? Date.parse(source.seen_at) : undefined
  const there = seen !== undefined && now - seen < GONE
  const waiting = `${source.waiting} ${source.waiting === 1 ? 'message waits' : 'messages wait'} to be sent`
  if (there && source.waiting === 0) return <p className="text-[13px] text-muted-foreground">Connected</p>
  if (there) return <p className="text-[13px] text-muted-foreground">Connected · {waiting}</p>
  return (
    <p className={source.waiting > 0 ? 'text-[13px] text-attention' : 'text-[13px] text-muted-foreground'}>
      {seen === undefined ? 'It has not connected yet' : `Not connected since ${when.format(seen)}`}
      {source.waiting > 0 && ` · ${waiting}`}
    </p>
  )
}
