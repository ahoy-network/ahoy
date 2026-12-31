import { useMutation, useQueryClient } from '@tanstack/react-query'

import { FormError } from '@/components/Field'
import { Rows, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { hidePresence } from '@/lib/api'
import { everyoneKey } from '@/lib/agents'
import { myPersonKey, useMyPerson } from '@/lib/people'

/** Whether others see when the caller is here, and the caller sees it of them. */
export function PresenceCard() {
  const client = useQueryClient()
  const me = useMyPerson().data
  const hide = useMutation({
    mutationFn: hidePresence,
    onSuccess: (saved) => {
      client.setQueryData(myPersonKey, saved)
      return client.invalidateQueries({ queryKey: everyoneKey })
    },
  })
  if (!me) return null
  const shows = !me.hides_presence
  return (
    <Section title="Presence">
      <Rows label="Presence">
        <SwitchRow
          title="Show when you are online"
          hint={
            shows
              ? 'People in this server see when you have Ahoy open, and when you last did.'
              : 'Nobody in this server sees when you have Ahoy open, and you do not see it of them.'
          }
          checked={shows}
          disabled={hide.isPending}
          onChange={(show) => hide.mutate(!show)}
        />
      </Rows>
      <FormError error={hide.error} />
    </Section>
  )
}
