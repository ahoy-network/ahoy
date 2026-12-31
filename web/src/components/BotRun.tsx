import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Row, Rows, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { ApiError, askBot, fetchBotLog, fetchBotRun, fetchBots, fetchRunners, type BotAction, type ProgramKind } from '@/lib/api'
import { botRunKey, botsKey, crowded, runnersKey, sayPlace, sayRun } from '@/lib/bots'
import { Permission } from '@/lib/permissions'

/**
 * Turns on and off a bot, or a connector, that Ahoy runs. Of one that runs somewhere else it only says so.
 * `online` is that it is connected to Ahoy.
 */
export function BotRun({ id, kind = 'bot', online }: { id: string; kind?: ProgramKind; online: boolean }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const key = botRunKey(id)
  const [reading, setReading] = useState(false)
  const run = useQuery({ queryKey: key, queryFn: () => fetchBotRun(id, kind), refetchInterval: 30_000, retry: false })
  const ask = useMutation({
    mutationFn: (action: BotAction) => askBot(id, action, kind),
    onSuccess: (now) => {
      client.setQueryData(key, now)
      return client.invalidateQueries({ queryKey: botsKey })
    },
  })
  const now = run.data
  if (!now) {
    const outside = run.error instanceof ApiError && run.error.status === 404
    return (
      outside && (
        <Section title="Running">
          <Rows label="Running">
            <Row title="Where it runs" hint="Outside Ahoy: in a program of yours, which connects with a key. It is turned on and off there." />
          </Rows>
        </Section>
      )
    )
  }

  const canWrite = kind === 'connector' || can(Permission.WorkspaceWrite)
  const blocked = !now.on && (now.missing.length > 0 || now.runner === 'none' || now.runner === 'unchosen')
  const why =
    now.runner === 'none'
      ? 'This server has no machine yet. An administrator adds it in Server settings, under Machines.'
      : now.runner === 'unchosen'
        ? `It has no machine to run on yet. An administrator chooses it in Server settings, under ${kind === 'bot' ? 'Bots' : 'Connectors'}.`
        : 'Fill in the settings it needs, below, to turn it on.'
  return (
    <Section title="Running">
      <Rows label="Running">
        <SwitchRow
          title="On"
          hint={blocked ? why : sayRun(now, online, kind)}
          readOnly={!canWrite}
          disabled={ask.isPending || blocked}
          checked={now.on}
          onChange={(on) => ask.mutate(on ? 'on' : 'off')}
        />
        {can(Permission.AdminAccess) && <Place id={id} online={online} />}
        {canWrite && now.on && (
          <Row
            title="Restart"
            hint={kind === 'bot' ? 'It finishes what it is answering and starts again, with the same files.' : 'It starts again, with the same files.'}
          >
            <Button variant="outline" size="sm" aria-label={`Restart the ${kind}`} disabled={ask.isPending} onClick={() => ask.mutate('restart')}>
              Restart
            </Button>
          </Row>
        )}
        {(now.on || now.state !== '') && now.runner !== 'none' && now.runner !== 'unchosen' && (
          <Row title="Log" hint="What it wrote last, to see what goes wrong.">
            <Button variant="outline" size="sm" aria-label="See the log" onClick={() => setReading(true)}>
              See it
            </Button>
          </Row>
        )}
        {canWrite && (now.on || now.state !== '') && (
          <Row
            title="Its files"
            hint={kind === 'bot' ? 'What it saved, such as where it is signed in and what it remembers.' : 'What it saved, such as its data and the account it is linked to.'}
          >
            <ConfirmButton
              danger
              label="Delete its files"
              question="Delete everything it saved? This cannot be undone."
              disabled={ask.isPending}
              onConfirm={() => ask.mutate('wipe')}
            />
          </Row>
        )}
      </Rows>
      {!now.on && !blocked && can(Permission.AdminAccess) && <Memory id={id} />}
      {now.on && now.state === 'failed' && now.detail && (
        <pre role="alert" className="max-h-60 overflow-auto rounded-lg border border-destructive/40 p-3 text-xs whitespace-pre-wrap">
          {now.detail}
        </pre>
      )}
      <FormError error={ask.error} />
      {reading && <Log id={id} kind={kind} onClose={() => setReading(false)} />}
    </Section>
  )
}

/** The machine where it runs, which only administrators may know. */
function Place({ id, online }: { id: string; online: boolean }) {
  const programs = useQuery({ queryKey: botsKey, queryFn: fetchBots, retry: false })
  const machines = useQuery({ queryKey: runnersKey, queryFn: fetchRunners, retry: false })
  const run = programs.data?.find((p) => p.id === id)
  if (!run || !machines.data) return null
  return (
    <Row title="Where it runs" hint={sayPlace(run, machines.data, online)}>
      <Button asChild variant="outline" size="sm">
        <Link to="/admin/machines">Machines</Link>
      </Button>
    </Row>
  )
}

/** Says, before turning it on, that its machine may run out of memory. */
function Memory({ id }: { id: string }) {
  const programs = useQuery({ queryKey: botsKey, queryFn: fetchBots, retry: false })
  const machines = useQuery({ queryKey: runnersKey, queryFn: fetchRunners, retry: false })
  const text = crowded(id, programs.data ?? [], machines.data ?? [])
  return text ? <p className="text-[13px] text-attention">{text}</p> : null
}

function Log({ id, kind, onClose }: { id: string; kind: ProgramKind; onClose: () => void }) {
  const log = useQuery({ queryKey: ['bot-log', id], queryFn: () => fetchBotLog(id, kind), gcTime: 0, retry: false })
  return (
    <Dialog
      title="Log"
      onClose={onClose}
      actions={
        <Button variant="outline" disabled={log.isFetching} onClick={() => void log.refetch()}>
          {log.isFetching ? 'Reading…' : 'Read it again'}
        </Button>
      }
    >
      {log.data && <pre className="text-xs whitespace-pre-wrap [overflow-wrap:anywhere]">{log.data.text || 'It has not written anything.'}</pre>}
      {log.isPending && <p role="status">Reading…</p>}
      <FormError error={log.error} />
    </Dialog>
  )
}
