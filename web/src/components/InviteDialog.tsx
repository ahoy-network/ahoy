import { useMutation, useQueryClient } from '@tanstack/react-query'
import { UserPlus } from 'lucide-react'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { RoomChips } from '@/components/Chips'
import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { InvitationList } from '@/components/InvitationList'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { inviteToServer, makeServerLink, saveDoor, type IssuedServerInvitation, type Room } from '@/lib/api'
import {
  addressesIn,
  deliveryText,
  doorKey,
  linkOf,
  useDoor,
  useInviting,
  useRefreshInvitations,
  useServerInvitations,
  useVisibleRooms,
} from '@/lib/invitations'
import { Permission } from '@/lib/permissions'
import { ROLE } from '@/lib/servers'
import { cn } from '@/lib/utils'

const DAYS = [1, 7, 30]
const USES = [1, 10, 25, 100]

/** Opens the dialog, for whoever may invite. */
export function InviteButton({ className }: { className?: string }) {
  const [open, setOpen] = useState(false)
  if (!useInviting().may) return null
  return (
    <>
      <Button size="sm" variant="outline" className={className} onClick={() => setOpen(true)}>
        <UserPlus aria-hidden /> Invite…
      </Button>
      {open && <InviteDialog onClose={() => setOpen(false)} />}
    </>
  )
}

/** Brings people to the server: by their email, or with a link that anyone may use. */
export function InviteDialog({ onClose }: { onClose: () => void }) {
  const { me, can } = useAuth()
  const { asks, paused } = useInviting()
  const [way, setWay] = useState<'email' | 'link'>('email')
  const title = `Invite people to ${me?.tenant.name ?? 'the server'}`
  if (paused) return <Paused title={title} onClose={onClose} />
  return (
    <Dialog title={title} onClose={onClose}>
      {!asks && (
        <div role="group" aria-label="How to invite" className="flex gap-1">
          {(['email', 'link'] as const).map((w) => (
            <button
              key={w}
              type="button"
              aria-pressed={way === w}
              className={cn(
                'h-8 rounded-md px-2.5 text-[13px] font-medium text-muted-foreground hover:bg-hover max-md:h-10',
                way === w && 'bg-selected text-foreground hover:bg-selected',
              )}
              onClick={() => setWay(w)}
            >
              {w === 'email' ? 'By email' : 'With a link'}
            </button>
          ))}
        </div>
      )}
      {asks || way === 'email' ? <ByEmail asks={asks} /> : <ByLink />}
      {!can(Permission.AdminAccess) && <Own />}
    </Dialog>
  )
}

function Paused({ title, onClose }: { title: string; onClose: () => void }) {
  const boss = useAuth().can(Permission.AdminAccess)
  const client = useQueryClient()
  const door = useDoor().data
  const resume = useMutation({
    mutationFn: () => saveDoor({ policy: door?.policy ?? 'approval', paused: false }),
    onSuccess: () => client.invalidateQueries({ queryKey: doorKey }),
  })
  return (
    <Dialog
      title={title}
      onClose={onClose}
      actions={
        boss && (
          <Button disabled={!door || resume.isPending} onClick={() => resume.mutate()}>
            Turn invitations on
          </Button>
        )
      }
    >
      <p>
        Invitations are paused. Nobody new can join until {boss ? 'you turn them on' : 'an administrator turns them on'}
        .
      </p>
      <FormError error={resume.error} />
    </Dialog>
  )
}

/** What an invitation can open: its author has to be able to let someone in. */
const opens = (r: Room) =>
  r.default || r.actions.includes('manage') || (r.visibility === 'team' && r.join_policy === 'open')

function useChosenRooms() {
  const rooms = useVisibleRooms()
  const [chosen, setChosen] = useState<string[]>([])
  const field = (
    <div className="space-y-1.5">
      <p className="text-sm font-medium">Channels they enter</p>
      {rooms.data && (
        <RoomChips
          label="Channels they enter"
          rooms={rooms.data.filter(opens)}
          chosen={(r) => chosen.includes(r.id)}
          fixed={(r) => r.default}
          onToggle={(r) => setChosen((now) => (now.includes(r.id) ? now.filter((id) => id !== r.id) : [...now, r.id]))}
        />
      )}
      <FormError error={rooms.error} />
    </div>
  )
  return { chosen, field }
}

interface Outcome {
  email: string
  made?: IssuedServerInvitation
  error?: Error
}

function ByEmail({ asks }: { asks: boolean }) {
  const boss = useAuth().can(Permission.AdminAccess)
  const refresh = useRefreshInvitations()
  const [text, setText] = useState('')
  const [role, setRole] = useState<'member' | 'admin'>('member')
  const [note, setNote] = useState('')
  const { chosen, field } = useChosenRooms()
  const invite = useMutation({
    mutationFn: async (): Promise<Outcome[]> => {
      const out: Outcome[] = []
      for (const email of addressesIn(text)) {
        try {
          out.push({ email, made: await inviteToServer({ email, role, rooms: chosen, note }) })
        } catch (error) {
          out.push({ email, error: error as Error })
        }
      }
      return out
    },
    onSuccess: (out) => {
      setText(
        out
          .filter((o) => o.error)
          .map((o) => o.email)
          .join(', '),
      ) // to correct them
      return refresh()
    },
  })
  return (
    <form
      aria-label="Invite by email"
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        invite.mutate()
      }}
    >
      <Field
        label="Emails"
        hint={asks ? 'An administrator has to approve it.' : 'Each invitation only works for its address.'}
      >
        {(p) => (
          <textarea
            {...p}
            required
            autoFocus
            rows={2}
            placeholder="ana@company.com, luis@company.com"
            className="w-full rounded-md border border-input bg-raised px-2.5 py-1.5 text-sm outline-none placeholder:text-faint focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50"
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        )}
      </Field>
      {field}
      {boss && (
        <Field label="Role">
          {(p) => (
            <Select {...p} className="block" value={role} onChange={(e) => setRole(e.target.value as typeof role)}>
              <option value="member">{ROLE.member}</option>
              <option value="admin">{ROLE.admin}</option>
            </Select>
          )}
        </Field>
      )}
      {asks && (
        <Field label="Note for the administrators (optional)">
          {(p) => <Input {...p} maxLength={280} value={note} onChange={(e) => setNote(e.target.value)} />}
        </Field>
      )}
      <div className="flex justify-end">
        <Button type="submit" disabled={invite.isPending || addressesIn(text).length === 0}>
          {invite.isPending ? 'Sending…' : asks ? 'Ask to invite' : 'Invite'}
        </Button>
      </div>
      {invite.data && (
        <ul aria-label="Invited" className="space-y-3 text-sm">
          {invite.data.map((o) => (
            <li key={o.email} className="space-y-2">
              <p>
                <strong>{o.email}: </strong>
                {o.made && (o.made.state === 'proposed' ? 'An administrator will decide.' : deliveryText(o.made))}
              </p>
              {o.made && linkOf(o.made) && <CopyLink url={linkOf(o.made) as string} label={`Link for ${o.email}`} />}
              <FormError error={o.error ?? null} />
            </li>
          ))}
        </ul>
      )}
    </form>
  )
}

function ByLink() {
  const refresh = useRefreshInvitations()
  const [days, setDays] = useState(7)
  const [uses, setUses] = useState(25)
  const { chosen, field } = useChosenRooms()
  const make = useMutation({
    mutationFn: () => makeServerLink({ days, max_uses: uses, rooms: chosen }),
    onSuccess: refresh,
  })
  const url = make.data && linkOf(make.data)
  return (
    <form
      aria-label="Invite with a link"
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        make.mutate()
      }}
    >
      <p className="text-muted-foreground">Anyone who has the link joins as a member.</p>
      {field}
      <div className="flex flex-wrap gap-3">
        <Field label="Works for">
          {(p) => (
            <Select {...p} className="block" value={days} onChange={(e) => setDays(Number(e.target.value))}>
              {DAYS.map((d) => (
                <option key={d} value={d}>
                  {d === 1 ? '1 day' : `${d} days`}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label="People who can use it">
          {(p) => (
            <Select {...p} className="block" value={uses} onChange={(e) => setUses(Number(e.target.value))}>
              {USES.map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      <FormError error={make.error} />
      {url && (
        <div role="status" className="space-y-2 text-sm">
          <p>The link is ready. Copy it now: it is not shown again.</p>
          <CopyLink key={url} url={url} />
        </div>
      )}
      <div className="flex justify-end">
        <Button type="submit" variant={url ? 'outline' : 'default'} disabled={make.isPending}>
          {url ? 'Create another link' : 'Create link'}
        </Button>
      </div>
    </form>
  )
}

/** What the caller invited, for someone who has no page with everyone's. */
function Own() {
  const mine = useServerInvitations().data ?? []
  if (mine.length === 0) return null
  return (
    <section aria-label="Your invitations" className="space-y-2 border-t pt-4">
      <h3 className="font-semibold">Your invitations</h3>
      <InvitationList items={mine} label="Your invitations" />
    </section>
  )
}
