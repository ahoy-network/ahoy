import { useQuery } from '@tanstack/react-query'

import { Field, FormError } from '@/components/Field'
import { Select } from '@/components/ui/select'
import { fetchJoinedRooms } from '@/lib/api'

/** Chooses one of the channels that the caller manages. */
export function ChannelField({ value, onChange, hint, except }: { value: string; onChange: (id: string) => void; hint: string; except?: string }) {
  const rooms = useQuery({ queryKey: ['rooms', 'managed'], queryFn: fetchJoinedRooms })
  const options = (rooms.data ?? []).filter((r) => r.actions.includes('manage') && r.id !== except).map((r) => ({ value: r.id, label: `#${r.slug}` }))
  if (rooms.isSuccess && options.length === 0) return <p>There is no {except ? 'other ' : ''}channel that you manage. Create one first, or ask to manage one.</p>
  return (
    <>
      <Field label="Channel" hint={hint}>
        {(p) => <Select {...p} className="w-full" value={value || undefined} placeholder="Choose a channel…" options={options} onChange={onChange} />}
      </Field>
      <FormError error={rooms.error} />
    </>
  )
}
