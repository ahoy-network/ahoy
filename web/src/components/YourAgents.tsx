import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { Rows, SelectRow } from '@/components/Rows'
import type { Option } from '@/components/ui/select'
import { changeHears, fetchEveryMember, type Hears, type Room, type RoomMember } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { nameOf, roomKeys } from '@/lib/rooms'

const HEARS: Option<Hears | ''>[] = [
  { value: '', label: 'Like every agent', hint: 'It answers when the channel says, as set above.' },
  { value: 'notices', label: 'Also to notices', hint: 'It also reads what other systems send here and what people say about it, and may answer.' },
  { value: 'all', label: 'To everything', hint: 'It reads every notice and all that people say here, and may answer. Not what other agents say.' },
]

/** What the caller's own agents answer in a room, which only the caller decides. */
export function YourAgents({ room }: { room: Room }) {
  const { me, can } = useAuth()
  const members = useQuery({ queryKey: roomKeys.everyMember(room.id), queryFn: () => fetchEveryMember(room.id) })
  const mine = members.data?.filter((m) => m.kind === 'agent' && m.user_id === me?.user.id) ?? []
  if (mine.length === 0 || !can(Permission.RoomWrite)) return null
  return (
    <Rows label="Your agents">
      {mine.map((m) => (
        <Entry key={m.id} room={room} agent={m} />
      ))}
    </Rows>
  )
}

function Entry({ room, agent }: { room: Room; agent: RoomMember }) {
  const client = useQueryClient()
  const change = useMutation({
    mutationFn: (hears: Hears | '') => changeHears(room.id, agent.id, hears),
    onSuccess: () => client.invalidateQueries({ queryKey: roomKeys.everyMember(room.id) }),
  })
  return (
    <>
      <SelectRow
        title={`When ${nameOf(agent)} answers`}
        value={change.isPending ? change.variables : (agent.hears ?? '')}
        options={HEARS}
        disabled={change.isPending}
        onChange={(hears) => change.mutate(hears)}
      />
      {change.error && (
        <li className="px-4 py-2">
          <FormError error={change.error} />
        </li>
      )}
    </>
  )
}
