import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'

import { ConfirmButton } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Select } from '@/components/ui/select'
import { useEveryone } from '@/lib/agents'
import type { Workspace } from '@/lib/api'

/** Choose someone of the server to be in charge of a bot, and hand it over. */
export function HandOverBot({
  bot,
  hand,
  onDone,
}: {
  bot: Pick<Workspace, 'owner_id' | 'handle' | 'name'>
  hand: (user: string) => Promise<void>
  onDone: () => unknown
}) {
  const people = useEveryone()
  const [next, setNext] = useState('')
  const give = useMutation({ mutationFn: () => hand(next), onSuccess: onDone })
  const heir = people.data?.find((p) => p.id === next)
  const name = bot.name || bot.handle

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Select
          aria-label={`Person in charge of ${name}`}
          value={next}
          disabled={give.isPending}
          placeholder="Choose a person…"
          options={(people.data ?? [])
            .filter((p) => p.id !== bot.owner_id)
            .map((p) => ({ value: p.id, label: p.name || p.handle, hint: `@${p.handle}`, also: p.handle }))}
          onChange={setNext}
        />
        {heir && (
          <ConfirmButton
            key={heir.id}
            label="Hand over"
            question={`Hand ${name} over to ${heir.name || heir.handle}? Its files, its keys and the secrets it was given are deleted.`}
            disabled={give.isPending}
            onConfirm={() => give.mutate()}
          />
        )}
      </div>
      <FormError error={give.error ?? people.error} />
    </div>
  )
}
