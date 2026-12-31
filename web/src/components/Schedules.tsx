import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Segmented } from '@/components/ui/segmented'
import { Textarea } from '@/components/ui/textarea'
import { createSchedule, deleteSchedule, fetchSchedules, type Room, type Schedule } from '@/lib/api'
import { usePaged } from '@/lib/paged'
import { daysText, today, WEEK } from '@/lib/schedules'
import { cn } from '@/lib/utils'

const when = new Intl.DateTimeFormat(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })

/** What the caller left written to be sent later in a room. Nobody else sees it before. */
export function Schedules({ room }: { room: Room }) {
  const queryKey = ['rooms', room.id, 'schedules']
  const schedules = usePaged(queryKey, (offset) => fetchSchedules(room.id, offset))
  const [adding, setAdding] = useState(false)
  return (
    <Section
      title="Your scheduled messages"
      about="Sent as yours at their time. Mention an agent and it answers, as if you had just written it."
      actions={
        <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
          Schedule a message…
        </Button>
      }
    >
      <PagedList query={schedules} label="Your scheduled messages" empty="None yet.">
        {(s) => <Entry room={room} schedule={s} queryKey={queryKey} />}
      </PagedList>
      {adding && <AddDialog room={room} queryKey={queryKey} onClose={() => setAdding(false)} />}
    </Section>
  )
}

function Entry({ room, schedule: s, queryKey }: { room: Room; schedule: Schedule; queryKey: string[] }) {
  const client = useQueryClient()
  const remove = useMutation({
    mutationFn: () => deleteSchedule(room.id, s.id),
    onSuccess: () => client.invalidateQueries({ queryKey }),
  })
  return (
    <>
      <div className="min-w-0 flex-1 basis-60">
        <p className="line-clamp-2 break-words whitespace-pre-wrap">{s.body}</p>
        {s.stopped ? (
          <p className="text-[13px] text-attention">Stopped: you could not write here when its time came.</p>
        ) : (
          <p className="text-[13px] text-muted-foreground">
            {s.weekdays.length > 0 && `${daysText(s.weekdays)} at ${s.time} (${s.timezone}) · next `}
            {when.format(new Date(s.next_at))}
          </p>
        )}
        <FormError error={remove.error} />
      </div>
      <ConfirmButton danger label="Delete" question="Delete it? It is not sent." disabled={remove.isPending} onConfirm={() => remove.mutate()} />
    </>
  )
}

function AddDialog({ room, queryKey, onClose }: { room: Room; queryKey: string[]; onClose: () => void }) {
  const client = useQueryClient()
  const form = useId()
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const [body, setBody] = useState('')
  const [how, setHow] = useState<'once' | 'weekly'>('once')
  const [day, setDay] = useState(today)
  const [time, setTime] = useState('09:00')
  const [weekdays, setWeekdays] = useState([1, 2, 3, 4, 5])
  const create = useMutation({
    mutationFn: () =>
      createSchedule(room.id, { body, timezone, time, ...(how === 'once' ? { day, weekdays: [] } : { weekdays }) }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey })
      onClose()
    },
  })
  return (
    <Dialog
      title={`Schedule a message in #${room.slug}`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" form={form} disabled={create.isPending || (how === 'weekly' && weekdays.length === 0)}>
            Schedule
          </Button>
        </>
      }
    >
      <form
        id={form}
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <Field label="Message" hint="To ask an agent, mention it with its whole name, like @ann/laptop.">
          {(p) => <Textarea {...p} required autoFocus rows={3} value={body} onChange={(e) => setBody(e.target.value)} />}
        </Field>
        <Segmented
          label="How often"
          value={how}
          options={[
            { value: 'once', label: 'Once' },
            { value: 'weekly', label: 'Every week' },
          ]}
          onChange={setHow}
        />
        {how === 'weekly' && (
          <div role="group" aria-label="Days" className="flex flex-wrap gap-1.5">
            {WEEK.map((d) => {
              const on = weekdays.includes(d.value)
              return (
                <button
                  key={d.value}
                  type="button"
                  aria-pressed={on}
                  aria-label={d.name}
                  className={cn(
                    'h-8 rounded-md border border-input bg-raised px-2.5 text-[13px] text-muted-foreground hover:bg-hover finger:h-10',
                    on && 'border-foreground font-medium text-foreground',
                  )}
                  onClick={() => setWeekdays(on ? weekdays.filter((x) => x !== d.value) : [...weekdays, d.value].sort())}
                >
                  {d.short}
                </button>
              )
            })}
          </div>
        )}
        <div className="flex gap-3">
          {how === 'once' && (
            <Field label="Day">
              {(p) => <Input {...p} type="date" required min={today()} value={day} onChange={(e) => setDay(e.target.value)} />}
            </Field>
          )}
          <Field label="Time" hint={timezone}>
            {(p) => <Input {...p} type="time" required value={time} onChange={(e) => setTime(e.target.value)} />}
          </Field>
        </div>
      </form>
      <FormError error={create.error} />
    </Dialog>
  )
}
