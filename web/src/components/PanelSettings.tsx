import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import { FormError } from '@/components/Field'
import { Rows, SelectRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import type { Option } from '@/components/ui/select'
import { fetchPanels, setPanel, type Panel, type Room } from '@/lib/api'
import { idOfPanel, warmPanel } from '@/lib/panels'
import { roomKeys } from '@/lib/rooms'

type Who = 'nobody' | 'members' | 'everyone'

const whoSees = (p: Panel): Who => (!p.shown ? 'nobody' : p.guests ? 'everyone' : 'members')

const options = (p: Panel): Option<Who>[] => [
  { value: 'nobody', label: 'Nobody', hint: `${p.connector} has it ready. It is not in this channel yet.` },
  { value: 'members', label: 'Members', hint: `Everyone here except guests opens it beside the conversation. ${p.connector} knows who looks.` },
  { value: 'everyone', label: 'Members and guests', hint: `Everyone here opens it beside the conversation. ${p.connector} knows who looks.` },
]

/** Which panels a channel has, for who manages it. It shows nothing when its connectors bring none. */
export function PanelSettings({ room }: { room: Room }) {
  const client = useQueryClient()
  const key = roomKeys.panels(room.id)
  const all = useQuery({ queryKey: key, queryFn: () => fetchPanels(room.id) })
  const change = useMutation({
    mutationFn: ({ panel, who }: { panel: Panel; who: Who }) =>
      setPanel(room.id, { source: panel.source, page: panel.page, shown: who !== 'nobody', guests: who === 'everyone' }),
    onSuccess: (now) => {
      client.setQueryData<Panel[]>(key, (before) => before?.map((p) => (idOfPanel(p) === idOfPanel(now) ? now : p)))
      if (now.shown) void warmPanel(room.id, now)
    },
  })
  if (!all.data?.length) return null
  return (
    <Section title="Panels" about="Pages of the connectors of this channel. Choose who sees each one.">
      <Rows label="Panels">
        {all.data.map((p) => (
          <SelectRow
            key={idOfPanel(p)}
            title={p.name}
            value={whoSees(p)}
            options={options(p)}
            disabled={change.isPending}
            onChange={(who) => change.mutate({ panel: p, who })}
          />
        ))}
      </Rows>
      <FormError error={change.error} />
    </Section>
  )
}
