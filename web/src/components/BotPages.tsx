import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Row, Rows, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { configureBot, fetchBotRun, fetchBotSetup, openBotPage, type BotPage } from '@/lib/api'
import { botRunKey, botSetupKey } from '@/lib/bots'
import { Permission } from '@/lib/permissions'

/** The pages that a bot has on the web. It shows nothing for one without any. */
export function BotPages({ bot }: { bot: string }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const [asking, setAsking] = useState<BotPage>()
  const setup = useQuery({ queryKey: botSetupKey(bot), queryFn: () => fetchBotSetup(bot), retry: false })
  const run = useQuery({ queryKey: botRunKey(bot), queryFn: () => fetchBotRun(bot), retry: false })
  const publish = useMutation({
    mutationFn: ({ id, on }: { id: string; on: boolean }) => configureBot(bot, { published: { [id]: on } }),
    onSuccess: (now) => {
      client.setQueryData(botSetupKey(bot), now)
      void client.invalidateQueries({ queryKey: botRunKey(bot) })
    },
  })
  const open = useMutation({ mutationFn: ({ page, place }: { page: string; place: number }) => enter(bot, page, place) })
  const pages = setup.data?.pages ?? []
  if (pages.length === 0) return null

  const up = !!run.data?.on && run.data.serving
  return (
    <Section title="Pages">
      <Rows label="Pages">
        {pages.map((p) => {
          if (p.addresses.length === 0) {
            return <Row key={p.id} title={p.name} hint="This server has no web address for the pages of bots yet. Whoever installed it adds one." />
          }
          if (p.access === 'public') {
            return (
              <SwitchRow
                key={p.id}
                title={p.name}
                hint={p.on ? <Addresses of={p.addresses} /> : 'Nobody can open it. Turned on, anyone with its address can, and the bot decides what they see.'}
                readOnly={!can(Permission.WorkspaceWrite)}
                disabled={publish.isPending}
                checked={p.on}
                onChange={(on) => (on ? setAsking(p) : publish.mutate({ id: p.id, on }))}
              />
            )
          }
          return (
            <Row key={p.id} title={p.name} hint={up ? 'Only you can open it.' : 'Only you can open it, while the bot is on.'}>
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
          Anyone on the internet with its address can open it, and the bot decides what they see. The bot restarts.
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

/** Opens a page in a tab. Its pass goes in a form, so no address has it. */
async function enter(bot: string, page: string, place: number) {
  // The tab opens with the click: later, the browser would block it.
  const name = `ahoy-page-${bot}-${page}-${place}`
  const tab = window.open('', name)
  if (!tab) throw new Error('The browser did not let the page open. Allow this site to open tabs.')
  try {
    const { address, pass } = await openBotPage(bot, page, place)
    const form = document.createElement('form')
    form.method = 'post'
    form.action = address
    form.target = name
    const field = document.createElement('input')
    field.type = 'hidden'
    field.name = 'pass'
    field.value = pass
    form.append(field)
    document.body.append(form)
    form.submit()
    form.remove()
    tab.opener = null
  } catch (err) {
    tab.close()
    throw err
  }
}
