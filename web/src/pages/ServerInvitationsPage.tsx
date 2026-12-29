import { useMutation, useQueryClient } from '@tanstack/react-query'

import { RoomChips } from '@/components/Chips'
import { FormError } from '@/components/Field'
import { InvitationList } from '@/components/InvitationList'
import { InviteButton } from '@/components/InviteDialog'
import { Row, Rows, Switch } from '@/components/Rows'
import { Select } from '@/components/ui/select'
import { saveDoor, setDefaultRoom, type Door, type Room } from '@/lib/api'
import { doorKey, useDoor, useServerInvitations, useVisibleRooms } from '@/lib/invitations'
import { roomKeys } from '@/lib/rooms'

const POLICY: Record<Door['policy'], { label: string; hint: string }> = {
  everyone: { label: 'Everyone', hint: 'Anyone in the server invites by email or with a link. If you change this, the links that members made stop working.' },
  approval: { label: 'With approval', hint: 'Members propose an email and an administrator decides.' },
  admins: { label: 'Only admins', hint: 'Members cannot invite.' },
}

/** How people get into the server. */
export function ServerInvitationsPage() {
  const open = useServerInvitations()
  return (
    <div className="space-y-8">
      <DoorRules />
      <Starts />
      <section aria-labelledby="open-invitations" className="space-y-3">
        <div className="flex items-center justify-between gap-3">
          <h2 id="open-invitations" className="font-semibold">
            Open invitations
          </h2>
          <InviteButton />
        </div>
        {open.data?.length === 0 && <p className="text-muted-foreground">No open invitations.</p>}
        {!!open.data?.length && <InvitationList items={open.data} label="Open invitations" />}
        <FormError error={open.error} />
      </section>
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
    <section aria-labelledby="door" className="space-y-3">
      <h2 id="door" className="font-semibold">
        Who joins
      </h2>
      {d && (
        <Rows label="Who joins">
          <Row title="Who can invite" hint={POLICY[d.policy].hint}>
            <Select
              aria-label="Who can invite"
              className="max-sm:w-40"
              value={d.policy}
              disabled={save.isPending}
              onChange={(e) => save.mutate({ ...d, policy: e.target.value as Door['policy'] })}
            >
              {Object.entries(POLICY).map(([policy, { label }]) => (
                <option key={policy} value={policy}>
                  {label}
                </option>
              ))}
            </Select>
          </Row>
          <Row
            title="Pause invitations"
            hint={
              d.paused
                ? 'Nobody new can join, not even with an invitation they already have.'
                : 'While they are paused nobody new can join. The invitations come back when you turn it off.'
            }
          >
            <Switch
              label="Pause invitations"
              checked={d.paused}
              disabled={save.isPending}
              onChange={(paused) => save.mutate({ ...d, paused })}
            />
          </Row>
        </Rows>
      )}
      <FormError error={save.error ?? door.error} />
    </section>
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
    <section aria-labelledby="starts" className="space-y-3">
      <div>
        <h2 id="starts" className="font-semibold">
          Channels where everyone starts
        </h2>
        <p className="text-muted-foreground">Whoever joins from now on enters them. Private channels cannot be one.</p>
      </div>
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
    </section>
  )
}
