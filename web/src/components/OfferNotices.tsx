import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell } from 'lucide-react'
import { useState } from 'react'

import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { fetchPush } from '@/lib/api'
import { isApp, STEPS, useWayToInstall } from '@/lib/install'
import { useTouch } from '@/lib/media'
import { canPush, deviceHere, pushKey, turnOn } from '@/lib/push'

const KEY = 'ahoy.push.offered'

/** Offers notices on a phone that has none, once: otherwise nobody finds them in the settings. */
export function OfferNotices() {
  const touch = useTouch()
  const install = useWayToInstall() === 'share' && !canPush()
  const [answered, setAnswered] = useState(() => localStorage.getItem(KEY) !== null)
  const may = canPush() && Notification.permission !== 'denied' && !deviceHere()
  if (answered || !(touch || isApp()) || !(may || install)) return null
  const done = () => {
    localStorage.setItem(KEY, 'yes')
    setAnswered(true)
  }
  return (
    <section aria-label="Notifications" className="m-5 mb-0 flex gap-3 rounded-lg border bg-card p-4">
      <Bell className="mt-0.5 size-5 shrink-0 text-muted-foreground" aria-hidden />
      <div className="min-w-0 flex-1 space-y-3">
        <div>
          <h2 className="font-semibold">Know when someone writes to you</h2>
          <p className="text-[13px] text-muted-foreground">
            {install ? `An iPhone only notifies from the installed app. ${STEPS.share}` : 'Also when your agent answers. A notification says who wrote, never what.'}
          </p>
        </div>
        {install ? (
          <Button variant="outline" onClick={done}>
            Got it
          </Button>
        ) : (
          <TurnOn onDone={done} />
        )}
      </div>
    </section>
  )
}

function TurnOn({ onDone }: { onDone: () => void }) {
  const client = useQueryClient()
  // Asked for before the tap: a phone only shows its question right after one.
  const key = useQuery({ queryKey: pushKey, queryFn: fetchPush }).data?.public_key
  const on = useMutation({
    mutationFn: turnOn,
    onSuccess: () => {
      onDone()
      return client.invalidateQueries({ queryKey: pushKey })
    },
  })
  return (
    <>
      <div className="flex gap-2">
        <Button disabled={!key || on.isPending} onClick={() => key && on.mutate(key)}>
          Turn on notifications
        </Button>
        <Button variant="ghost" onClick={onDone}>
          Not now
        </Button>
      </div>
      <FormError error={on.error} />
    </>
  )
}
