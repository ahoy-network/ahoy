import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Row, Rows, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { configureBot, fetchBotRun, fetchBotSetup, type BotPage, type ProgramKind } from '@/lib/api'
import { openInTab } from '@/lib/botPages'
import { botRunKey, botSetupKey } from '@/lib/bots'
import { Permission } from '@/lib/permissions'

/** The pages that a bot, or a connector, has on the web. It shows nothing for one without any. */
export function BotPages({ bot, kind = 'bot' }: { bot: string; kind?: ProgramKind }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const [asking, setAsking] = useState<BotPage>()
  const setup = useQuery({ queryKey: botSetupKey(bot), queryFn: () => fetchBotSetup(bot, kind), retry: false })
  const run = useQuery({ queryKey: botRunKey(bot), queryFn: () => fetchBotRun(bot, kind), retry: false })
  const publish = useMutation({
    mutationFn: ({ id, on }: { id: string; on: boolean }) => configureBot(bot, { published: { [id]: on } }, kind),
    onSuccess: (now) => {
      client.setQueryData(botSetupKey(bot), now)
      void client.invalidateQueries({ queryKey: botRunKey(bot) })
    },
  })
  const open = useMutation({ mutationFn: ({ page, place }: { page: string; place: number }) => openInTab(bot, page, place, kind) })
  const pages = setup.data?.pages ?? []
  if (pages.length === 0) return null

  // Whoever administers the server is in charge of its connectors.
  const only = kind === 'bot' ? 'Only you can open it' : 'Only administrators can open it'
  const up = !!run.data?.on && run.data.serving
  return (
    <Section title="Pages">
      <Rows label="Pages">
        {pages.map((p) => {
          if (p.addresses.length === 0) {
            return <Row key={p.id} title={p.name} hint="This server has no web address for these pages yet. Whoever installed it adds one." />
          }
          if (p.access === 'channel') {
            return <Row key={p.id} title={p.name} hint="It opens beside the conversation. Whoever manages the channel decides who sees it, in the settings of the channel." />
          }
          if (p.access === 'public') {
            return (
              <SwitchRow
                key={p.id}
                title={p.name}
                hint={p.on ? <Addresses of={p.addresses} /> : `Nobody can open it. Turned on, anyone with its address can, and the ${kind} decides what they see.`}
                readOnly={kind === 'bot' && !can(Permission.WorkspaceWrite)}
                disabled={publish.isPending}
                checked={p.on}
                onChange={(on) => (on ? setAsking(p) : publish.mutate({ id: p.id, on }))}
              />
            )
          }
          if (p.beside === 'turns') {
            return <Row key={p.id} title={p.name} hint="It is beside your conversations with the bot, in Details. There you take its control and give it back. Only you see it." />
          }
          return (
            <Row key={p.id} title={p.name} hint={`${only}${up ? '' : `, while the ${kind} is on`}.${p.beside ? ' It is also beside the conversations with the bot, in Details.' : ''}`}>
              <div className="flex flex-wrap gap-2">
                {p.addresses.map((_, i) => (
                  <Button
                    key={i}
                    variant="outline"
                    size="sm"
                    aria-label={p.addresses.length > 1 ? `Open ${p.name}, environment ${i + 1}` : `Open ${p.name}`}
                    disabled={!up || open.isPending}
                    onClick={() => open.mutate({ page: p.id, place: i + 1 })}
                  >
                    {p.addresses.length > 1 ? `Open ${i + 1}` : 'Open'}
                  </Button>
                ))}
              </div>
            </Row>
          )
        })}
      </Rows>
      <FormError error={(asking ? null : publish.error) ?? open.error} />
      {asking && (
        <ConfirmDialog
          title={`Turn on ${asking.name}?`}
          action="Turn on"
          pending={publish.isPending}
          error={publish.error}
          onClose={() => setAsking(undefined)}
          onConfirm={() => publish.mutate({ id: asking.id, on: true }, { onSuccess: () => setAsking(undefined) })}
        >
          Anyone on the internet with its address can open it, and the {kind} decides what they see. The {kind} restarts.
        </ConfirmDialog>
      )}
    </Section>
  )
}

function Addresses({ of }: { of: string[] }) {
  return (
    <>
      Anyone with the address can open it.
      {of.map((a) => (
        <a key={a} href={a} target="_blank" rel="noopener noreferrer" className="block break-all underline underline-offset-2">
          {a}
        </a>
      ))}
    </>
  )
}
