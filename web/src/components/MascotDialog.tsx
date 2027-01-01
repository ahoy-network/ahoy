import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Dices } from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Mascot } from '@/components/Mascot'
import { Button } from '@/components/ui/button'
import { setMascot } from '@/lib/api'
import { anyMascot, CHARACTERS, COLORS, EXTRAS, EYES, namesOf, type Look, type Mood } from '@/lib/mascots'
import { picturesKey, useMascot } from '@/lib/pictures'
import { cn } from '@/lib/utils'

const MOODS: Record<Mood, string> = { awake: 'Online', working: 'Working', waiting: 'Needs you', asleep: 'Offline' }

/** Makes the mascot of an agent, part by part. */
export function MascotDialog({ agent, name, onClose }: { agent: string; name: string; onClose: () => void }) {
  const client = useQueryClient()
  const now = useMascot(agent)
  const [look, setLook] = useState<Look>(() => now ?? anyMascot())
  const [mood, setMood] = useState<Mood>('awake')
  const save = useMutation({
    mutationFn: () => setMascot(agent, look),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: picturesKey })
      onClose()
    },
  })
  const tile = (part: Partial<Look>) => <Mascot look={{ ...look, ...part }} className="size-10" />
  return (
    <Dialog
      title={`Mascot of ${name}`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={save.isPending} onClick={() => save.mutate()}>
            {save.isPending ? 'Saving…' : 'Save'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col items-center gap-3">
        <Mascot look={look} mood={mood} lively className="mt-2 size-32" />
        <div role="group" aria-label="See it" className="grid grid-cols-2 gap-1 sm:flex">
          {namesOf(MOODS).map((m) => (
            <Choice key={m} on={m === mood} className="h-8 rounded-full px-3 text-[13px] finger:h-10" onClick={() => setMood(m)}>
              {MOODS[m]}
            </Choice>
          ))}
        </div>
        <Button variant="outline" size="sm" onClick={() => setLook(anyMascot())}>
          <Dices aria-hidden />
          Surprise me
        </Button>
      </div>
      <Part title="Character">
        {namesOf(CHARACTERS).map((character) => (
          <Choice key={character} label={CHARACTERS[character]} on={look.character === character} onClick={() => setLook({ ...look, character })}>
            {tile({ character })}
          </Choice>
        ))}
      </Part>
      <Part title="Color">
        {namesOf(COLORS).map((color) => (
          <Choice key={color} label={COLORS[color].name} on={look.color === color} className="rounded-full p-1.5" onClick={() => setLook({ ...look, color })}>
            <span className="block size-7 rounded-full" style={{ background: COLORS[color].body }} />
          </Choice>
        ))}
      </Part>
      <Part title="Eyes">
        {namesOf(EYES).map((eyes) => (
          <Choice key={eyes} label={EYES[eyes]} on={look.eyes === eyes} onClick={() => setLook({ ...look, eyes })}>
            {tile({ eyes })}
          </Choice>
        ))}
      </Part>
      <Part title="Extra">
        {namesOf(EXTRAS).map((extra) => (
          <Choice key={extra} label={EXTRAS[extra]} on={look.extra === extra} onClick={() => setLook({ ...look, extra })}>
            {tile({ extra })}
          </Choice>
        ))}
      </Part>
      <FormError error={save.error} />
    </Dialog>
  )
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={title} className="space-y-1.5">
      <p aria-hidden className="text-[13px] font-medium text-muted-foreground">
        {title}
      </p>
      <div className="flex flex-wrap gap-1">{children}</div>
    </div>
  )
}

function Choice({ label, on, className, onClick, children }: { label?: string; on: boolean; className?: string; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={on}
      className={cn(
        'rounded-[14px] border-2 border-transparent p-0.5 font-medium text-muted-foreground outline-none hover:bg-hover focus-visible:ring-[3px] focus-visible:ring-ring/50',
        on && 'border-foreground text-foreground',
        className,
      )}
      onClick={onClick}
    >
      {children}
    </button>
  )
}
