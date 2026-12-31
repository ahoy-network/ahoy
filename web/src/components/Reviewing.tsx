import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Row } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { fetchTrusting, reviewAgain, sendDraft, type Draft, type Room } from '@/lib/api'
import { goesTo } from '@/lib/drafts'
import { inboxKeys } from '@/lib/inbox'
import { roomKeys, titleOf } from '@/lib/rooms'
import { useLive } from '@/live/context'

/** Where an agent that the caller reviews writes without it, to take that back. */
export function WritesAlone({ agent, readOnly }: { agent: string; readOnly: boolean }) {
  const client = useQueryClient()
  const places = useQuery({ queryKey: roomKeys.trusting(agent), queryFn: () => fetchTrusting(agent) })
  const review = useMutation({
    mutationFn: (room: string) => reviewAgain(room, agent),
    onSettled: () => client.invalidateQueries({ queryKey: roomKeys.trusting(agent) }),
  })
  const nameOfPlace = (r: Room) => (r.kind === 'dm' ? titleOf(r) : `#${r.slug}`)
  return (
    <>
      {places.data?.map((r) => (
        <Row key={r.id} title={nameOfPlace(r)} hint="It writes here without your review. Files still wait for you, if you approve them.">
          {!readOnly && (
            <Button variant="outline" size="sm" aria-label={`Review again in ${nameOfPlace(r)}`} disabled={review.isPending} onClick={() => review.mutate(r.id)}>
              Review again
            </Button>
          )}
        </Row>
      ))}
      <FormError error={places.error ?? review.error} />
    </>
  )
}

/** What waited when the caller stopped reviewing an agent. Nothing goes without them saying so. */
export function LetGo({ name, drafts, onClose }: { name: string; drafts: Draft[]; onClose: () => void }) {
  const client = useQueryClient()
  const live = useLive()
  // As the caller left it, when they were changing it.
  const textOf = (d: Draft) => live.conversation(d.room.id).drafts.get(`draft:${d.id}`) ?? d.body
  const send = useMutation({
    mutationFn: async () => {
      for (const d of drafts) {
        await sendDraft(d.id, textOf(d).trim())
        live.conversation(d.room.id).drafts.delete(`draft:${d.id}`)
        live.conversation(d.room.id).hear()
      }
    },
    onSuccess: onClose,
    onSettled: () => client.invalidateQueries({ queryKey: inboxKeys.drafts }),
  })
  const one = drafts.length === 1
  return (
    <Dialog
      title={one ? 'A message was waiting for you' : `${drafts.length} messages were waiting for you`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" disabled={send.isPending} onClick={onClose}>
            Decide one by one
          </Button>
          <Button disabled={send.isPending || drafts.length === 0} onClick={() => send.mutate()}>
            {one ? 'Send it' : `Send all ${drafts.length}`}
          </Button>
        </>
      }
    >
      <p>
        From now on {name} writes by itself. {one ? 'This one is' : 'These are'} from before, and {one ? 'stays' : 'stay'} in Waiting for you until you decide.
      </p>
      <ul aria-label="Messages that wait" className="max-h-72 space-y-3 overflow-y-auto">
        {drafts.map((d) => (
          <li key={d.id} className="border-l-2 pl-3 text-sm">
            <p className="text-[13px] text-muted-foreground">For {goesTo(d)}</p>
            <p className="break-words whitespace-pre-wrap">{textOf(d)}</p>
            {d.files?.map((f) => (
              <p key={f.id} className="break-words text-muted-foreground">
                {f.name}
              </p>
            ))}
          </li>
        ))}
      </ul>
      <FormError error={send.error} />
    </Dialog>
  )
}
