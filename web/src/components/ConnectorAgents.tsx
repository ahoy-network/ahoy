import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Rows, SelectRow } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Select, type Option } from '@/components/ui/select'
import {
  fetchEveryMember,
  linkConnectorAgent,
  unlinkConnectorAgent,
  type ConnectorAgent,
  type ConnectorTool,
  type Grant,
  type NoticeSource,
  type Room,
} from '@/lib/api'
import { nameOf, roomKeys } from '@/lib/rooms'

const GRANTS: Option<Grant | ''>[] = [
  { value: '', label: 'No' },
  { value: 'ask', label: 'With your approval' },
  { value: 'free', label: 'By itself' },
]

const toolName = ({ name }: ConnectorTool) => (name === 'reply' ? 'Answer people outside' : name.charAt(0).toUpperCase() + name.slice(1).replaceAll('_', ' '))

/** What an agent does with a connector, in a few words. */
function does(agent: ConnectorAgent, source: NoticeSource): string {
  const may = source.tools.filter((t) => agent.tools[t.name])
  if (may.length === 0) return 'only reads it'
  return may.map((t) => toolName(t).toLowerCase()).join(', ')
}

/** The agents that hear a connector, and what each may do with it. */
export function ConnectorAgents({ room, source, queryKey }: { room: Room; source: NoticeSource; queryKey: string[] }) {
  const me = useAuth().me?.user.id
  const client = useQueryClient()
  const [open, setOpen] = useState<ConnectorAgent | 'new'>()
  const remove = useMutation({
    mutationFn: (agent: string) => unlinkConnectorAgent(room.id, source.id, agent),
    onSuccess: () => client.invalidateQueries({ queryKey }),
  })
  return (
    <div className="basis-full space-y-1.5">
      {source.agents.length > 0 && (
        <ul aria-label={`Agents of ${source.name}`} className="space-y-1">
          {source.agents.map((a) => (
            <li key={a.workspace_id} className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px]">
              <span className="min-w-0 flex-1 basis-60">
                <b className="font-medium">{nameOf(a)}</b> <span className="text-muted-foreground">{does(a, source)}</span>
              </span>
              {a.owner_id === me && (
                <Button size="sm" variant="ghost" aria-label={`Change ${nameOf(a)}`} onClick={() => setOpen(a)}>
                  Change
                </Button>
              )}
              <ConfirmButton
                label="Take away"
                question={`Take ${source.name} away from ${nameOf(a)}?`}
                disabled={remove.isPending}
                onConfirm={() => remove.mutate(a.workspace_id)}
              />
            </li>
          ))}
        </ul>
      )}
      <FormError error={remove.error} />
      <Button size="sm" variant="ghost" className="-ml-2.5" onClick={() => setOpen('new')}>
        Give it to an agent…
      </Button>
      {open && <Give room={room} source={source} agent={open === 'new' ? undefined : open} queryKey={queryKey} onClose={() => setOpen(undefined)} />}
    </div>
  )
}

function Give({
  room,
  source,
  agent,
  queryKey,
  onClose,
}: {
  room: Room
  source: NoticeSource
  /** The one that has it already. */
  agent?: ConnectorAgent
  queryKey: string[]
  onClose: () => void
}) {
  const me = useAuth().me?.user.id
  const client = useQueryClient()
  const members = useQuery({ queryKey: roomKeys.everyMember(room.id), queryFn: () => fetchEveryMember(room.id), enabled: !agent })
  const mine = (members.data ?? []).filter(
    (m) => m.kind === 'agent' && m.user_id === me && !source.agents.some((a) => a.workspace_id === m.workspace_id),
  )
  const [chosen, setChosen] = useState(agent?.workspace_id)
  const [tools, setTools] = useState<Record<string, Grant>>(agent?.tools ?? {})
  const save = useMutation({
    mutationFn: (to: string) => linkConnectorAgent(room.id, source.id, to, tools),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey })
      onClose()
    },
  })
  const allow = (name: string, how: Grant | '') =>
    setTools((now) => {
      const next = { ...now }
      if (how) next[name] = how
      else delete next[name]
      return next
    })
  const none = !agent && members.isSuccess && mine.length === 0
  return (
    <Dialog
      title={agent ? `${source.name} for ${nameOf(agent)}` : `Give ${source.name} to an agent`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!chosen || save.isPending} onClick={() => chosen && save.mutate(chosen)}>
            Save
          </Button>
        </>
      }
    >
      {none && <p>None of your agents can take it. Add one to this channel first.</p>}
      {!agent && !none && (
        <Field label="Agent" hint="It reads what the connector brings, and what people say about it.">
          {(p) => (
            <Select
              {...p}
              aria-label="Agent"
              className="w-full"
              value={chosen}
              options={mine.map((m) => ({ value: m.workspace_id ?? '', label: nameOf(m) }))}
              onChange={setChosen}
            />
          )}
        </Field>
      )}
      {!none && source.tools.length > 0 && (
        <div className="space-y-1.5">
          <h3 className="text-[13px] font-medium">What it may do</h3>
          <Rows label="What it may do">
            {source.tools.map((t) => (
              <SelectRow
                key={t.name}
                title={toolName(t)}
                hint={
                  t.name === 'reply' ? (
                    'They read exactly what it writes.'
                  ) : (
                    <>
                      {t.description} {t.for === 'customer' ? 'Only while it attends to someone outside.' : 'Never while it attends to someone outside.'}
                      {t.delicate && ' It cannot be undone, or matters to someone: better with your approval.'}
                    </>
                  )
                }
                value={tools[t.name] ?? ''}
                options={GRANTS}
                onChange={(how) => allow(t.name, how)}
              />
            ))}
          </Rows>
        </div>
      )}
      <FormError error={members.error ?? save.error} />
    </Dialog>
  )
}
