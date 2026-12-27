import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { Diff } from '@/components/context/Diff'
import { History } from '@/components/context/History'
import { SignedBy } from '@/components/context/SignedBy'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { ApiError, saveContext, type ContextDocument, type ContextOf, type ContextVersion } from '@/lib/api'
import { clean, contextKeys, draftKey, SECTIONS, type ContextDraft } from '@/lib/context'
import { piecesOf } from '@/lib/mentions'
import { nameOf } from '@/lib/rooms'
import { useLive } from '@/live/context'

const MAX = 20_000 // characters, as the server counts them

/** A section of a context, with its editor and its history. */
export function Section({ of, current, canEdit }: { of: ContextOf; current: ContextVersion; canEdit: boolean }) {
  const client = useQueryClient()
  const { contextDrafts: drafts } = useLive()
  const key = draftKey(of, current.section)
  const [draft, setDraft] = useState(() => drafts.get(key))
  const [history, setHistory] = useState(false)
  const { title, hint } = SECTIONS[current.section]

  const write = (next?: ContextDraft) => {
    if (next) drafts.set(key, next)
    else drafts.delete(key)
    setDraft(next)
  }
  const refresh = (now?: ContextVersion) => {
    if (now) {
      client.setQueryData<ContextDocument>(
        contextKeys.document(of),
        (doc) =>
          doc && {
            ...doc,
            sections: doc.sections.map((s) => (s.section === now.section && s.version < now.version ? now : s)),
          },
      )
    }
    void client.invalidateQueries({ queryKey: contextKeys.all })
  }

  return (
    <section aria-label={title} className="space-y-3 rounded-xl border p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="text-lg font-semibold">{title}</h2>
          <p className="text-sm text-muted-foreground">{hint}</p>
        </div>
        <div className="flex gap-2">
          {current.version > 0 && (
            <Button
              variant="ghost"
              size="sm"
              aria-label={`History of ${title}`}
              aria-expanded={history}
              onClick={() => setHistory(!history)}
            >
              History
            </Button>
          )}
          {canEdit && !draft && (
            <Button
              variant="outline"
              size="sm"
              aria-label={`Edit ${title}`}
              onClick={() => write({ base: current.version, body: current.body })}
            >
              Edit
            </Button>
          )}
        </div>
      </div>
      {canEdit && draft ? (
        <Editor
          of={of}
          current={current}
          draft={draft}
          onWrite={write}
          onSaved={(saved, sent) => {
            // What was written while it was being sent stays.
            if (drafts.get(key) === sent) write()
            refresh(saved)
          }}
          onRefused={() => refresh()}
        />
      ) : (
        <Text body={current.body} written={current.version > 0} />
      )}
      <SignedBy version={current} />
      {history && <History of={of} current={current} canEdit={canEdit} onChanged={refresh} />}
    </section>
  )
}

function Text({ body, written }: { body: string; written: boolean }) {
  if (!body) return <p className="text-sm text-muted-foreground">{written ? 'Empty.' : 'Nobody has written this yet.'}</p>
  return (
    <p className="text-sm break-words whitespace-pre-wrap">
      {piecesOf(body, []).map((piece, i) =>
        piece.kind === 'link' ? (
          <a key={i} href={piece.text} target="_blank" rel="noreferrer" className="underline underline-offset-2">
            {piece.text}
          </a>
        ) : (
          piece.text
        ),
      )}
    </p>
  )
}

/** When the section moves on while someone writes, they choose which text stays. */
function Editor({
  of,
  current,
  draft,
  onWrite,
  onSaved,
  onRefused,
}: {
  of: ContextOf
  current: ContextVersion
  draft: ContextDraft
  onWrite: (draft?: ContextDraft) => void
  onSaved: (saved: ContextVersion, sent: ContextDraft) => void
  onRefused: () => void
}) {
  const { title } = SECTIONS[current.section]
  const body = clean(draft.body)
  const length = [...body].length
  const same = body === current.body
  const behind = draft.base < current.version
  const save = useMutation({
    mutationFn: ({ base, sent }: { base: number; sent: ContextDraft }) =>
      saveContext(of, current.section, base, clean(sent.body)),
    onSuccess: (saved, { sent }) => onSaved(saved, sent),
    onError: onRefused,
  })
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const submit = () => save.mutate({ base: current.version, sent: draft })

  return (
    <div className="space-y-3">
      <textarea
        aria-label={title}
        autoFocus
        readOnly={save.isPending}
        className="field-sizing-content max-h-[60vh] min-h-24 w-full resize-none rounded-md border border-input bg-background px-3 py-1.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50"
        value={draft.body}
        onChange={(e) => onWrite({ ...draft, body: e.target.value })}
      />
      {length > MAX && (
        <p role="alert" className="text-sm text-destructive">
          Too long by {(length - MAX).toLocaleString()} characters.
        </p>
      )}
      {behind && !same && (
        <div role="alert" className="space-y-2 rounded-md border border-amber-500 bg-amber-500/10 p-3 text-sm">
          <p className="font-medium">{nameOf(current.author)} changed this section while you were writing.</p>
          <p>This is what saving your text would do to theirs. You can keep editing before you decide.</p>
          <Diff label="Your changes over theirs" from={current.body} to={body} />
        </div>
      )}
      {behind && same && <p className="text-sm text-muted-foreground">The section already says what you wrote.</p>}
      <div className="flex flex-wrap items-center gap-2">
        {!same && (
          <Button size="sm" disabled={save.isPending || length > MAX} onClick={submit}>
            {behind ? 'Save mine over it' : 'Save'}
          </Button>
        )}
        {same ? (
          <Button variant="ghost" size="sm" onClick={() => onWrite()}>
            Close
          </Button>
        ) : (
          <ConfirmButton
            label="Discard"
            question="Throw away what you wrote?"
            disabled={save.isPending}
            onConfirm={() => onWrite()}
          />
        )}
      </div>
      <FormError error={conflict ? null : save.error} />
    </div>
  )
}
