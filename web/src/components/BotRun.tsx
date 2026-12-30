import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Row, Rows, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { useTeamAgents } from '@/lib/agents'
import { askBot, fetchBotLog, fetchBotRun, type BotAction, type Workspace } from '@/lib/api'
import { botRunKey, sayRun } from '@/lib/bots'
import { Permission } from '@/lib/permissions'

/** Turns on and off a bot that Ahoy runs. It shows nothing for one that runs somewhere else. */
export function BotRun({ bot }: { bot: Workspace }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const key = botRunKey(bot.id)
  const [reading, setReading] = useState(false)
  const run = useQuery({ queryKey: key, queryFn: () => fetchBotRun(bot.id), refetchInterval: 30_000, retry: false })
  const online = !!useTeamAgents(can(Permission.TeamRead)).data?.find((a) => a.id === bot.id)?.session?.online
  const ask = useMutation({ mutationFn: (action: BotAction) => askBot(bot.id, action), onSuccess: (now) => client.setQueryData(key, now) })
  const now = run.data
  if (!now) return null

  const canWrite = can(Permission.WorkspaceWrite)
  const blocked = !now.on && (now.missing.length > 0 || now.runner === 'none' || now.runner === 'unchosen')
  const why =
    now.runner === 'none'
      ? 'This server has no machine for its bots yet. An administrator adds it in Server settings, under Bots.'
      : now.runner === 'unchosen'
        ? 'It has no machine to run on yet. An administrator chooses it in Server settings, under Bots.'
        : 'Fill in the settings it needs, below, to turn it on.'
  return (
    <Section title="Running">
      <Rows label="Running">
        <SwitchRow
          title="On"
          hint={blocked ? why : sayRun(now, online)}
          readOnly={!canWrite}
          disabled={ask.isPending || blocked}
          checked={now.on}
          onChange={(on) => ask.mutate(on ? 'on' : 'off')}
        />
        {canWrite && now.on && (
          <Row title="Restart" hint="It finishes what it is answering and starts again, with the same files.">
            <Button variant="outline" size="sm" aria-label="Restart the bot" disabled={ask.isPending} onClick={() => ask.mutate('restart')}>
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
          <Row title="Its files" hint="What it saved, such as where it is signed in and what it remembers.">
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
      {now.on && now.state === 'failed' && now.detail && (
        <pre role="alert" className="max-h-60 overflow-auto rounded-lg border border-destructive/40 p-3 text-xs whitespace-pre-wrap">
          {now.detail}
        </pre>
      )}
      <FormError error={ask.error} />
      {reading && <Log bot={bot.id} onClose={() => setReading(false)} />}
    </Section>
  )
}

function Log({ bot, onClose }: { bot: string; onClose: () => void }) {
  const log = useQuery({ queryKey: ['bot-log', bot], queryFn: () => fetchBotLog(bot), gcTime: 0, retry: false })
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
