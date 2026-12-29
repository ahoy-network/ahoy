import { useMutation, useQueryClient } from '@tanstack/react-query'

import { RoomChips } from '@/components/Chips'
import { FormError } from '@/components/Field'
import { InvitationList } from '@/components/InvitationList'
import { InviteButton } from '@/components/InviteDialog'
import { Rows, SelectRow, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import type { Option } from '@/components/ui/select'
import { saveDoor, setDefaultRoom, type Door, type Room } from '@/lib/api'
import { doorKey, useDoor, useServerInvitations, useVisibleRooms } from '@/lib/invitations'
import { roomKeys } from '@/lib/rooms'

const POLICY: Option<Door['policy']>[] = [
  { value: 'everyone', label: 'Everyone', hint: 'Any member invites by email or with a link.' },
  { value: 'approval', label: 'Everyone, with approval', hint: 'Members propose someone, and an admin decides.' },
  { value: 'admins', label: 'Only admins', hint: 'Members cannot invite.' },
]

/** How people get into the server. */
export function ServerInvitationsPage() {
  const open = useServerInvitations()
  return (
    <div className="space-y-10">
      <DoorRules />
      <Starts />
      <Section title="Open invitations" actions={<InviteButton />}>
        {open.data?.length === 0 && <p className="text-muted-foreground">No open invitations.</p>}
        {!!open.data?.length && <InvitationList items={open.data} label="Open invitations" />}
        <FormError error={open.error} />
      </Section>
    </div>
  )
}

function DoorRules() {
  const client = useQueryClient()
  const door = useDoor()
  const save = useMutation({
    mutationFn: saveDoor,
    onSuccess: (_, saved) => client.setQueryData(doorKey, saved),
  })
  const d = door.data
  return (
    <Section title="Who joins">
      {d && (
        <Rows label="Who joins">
          <SelectRow
            title="Who can invite"
            hint={d.policy === 'everyone' ? `${POLICY[0]?.hint} If you change this, their links stop working.` : undefined}
            value={d.policy}
            options={POLICY}
            disabled={save.isPending}
            onChange={(policy) => save.mutate({ ...d, policy })}
          />
          <SwitchRow
            title="Pause invitations"
            hint={
              d.paused
                ? 'Nobody new can join, not even with an invitation they already have.'
                : 'Closes the door for a while. The invitations work again when you turn this off.'
            }
            checked={d.paused}
            disabled={save.isPending}
            onChange={(paused) => save.mutate({ ...d, paused })}
          />
        </Rows>
      )}
      <FormError error={save.error ?? door.error} />
    </Section>
  )
}

function Starts() {
  const client = useQueryClient()
  const rooms = useVisibleRooms()
  const change = useMutation({
    mutationFn: (r: Room) => setDefaultRoom(r.id, !r.default),
    onSettled: () => client.invalidateQueries({ queryKey: roomKeys.lists }),
  })
  const team = rooms.data?.filter((r) => r.visibility === 'team')
  return (
    <Section
      title="Channels where everyone starts"
      about="New members enter these channels when they join. Private channels cannot be chosen."
    >
      {team?.length === 0 && <p className="text-muted-foreground">There is no channel open to the server yet.</p>}
      {team && (
        <RoomChips
          label="Channels where everyone starts"
          rooms={team}
          chosen={(r) => r.default}
          disabled={change.isPending}
          onToggle={(r) => change.mutate(r)}
        />
      )}
      <FormError error={change.error ?? rooms.error} />
    </Section>
  )
}
