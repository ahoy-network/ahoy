import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useParams } from 'react-router-dom'

import { BackLink } from '@/components/BackLink'
import { BotPages } from '@/components/BotPages'
import { BotRun } from '@/components/BotRun'
import { BotSetup } from '@/components/BotSetup'
import { ConnectorSettings } from '@/components/ConnectorSettings'
import { ConnectorState } from '@/components/ConnectorState'
import { FormError } from '@/components/Field'
import { LinkPhone } from '@/components/LinkPhone'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { fetchEveryConnector } from '@/lib/api'
import { connected, unlinked } from '@/lib/connectors'

/** The code of a connector: its zip, what it lets configure, and whether it is on. */
export function ServerConnectorPage() {
  const { id = '' } = useParams()
  const [asking, setAsking] = useState<'link' | 'settings'>()
  const all = useQuery({ queryKey: ['admin', 'connectors', 'every'], queryFn: fetchEveryConnector, refetchInterval: 10_000 })
  const c = all.data?.find((x) => x.id === id && x.kind === 'app')
  const close = () => {
    setAsking(undefined)
    void all.refetch()
  }
  const back = (
    <BackLink to="/admin/connectors" className="text-[13px] text-link underline-offset-4 hover:underline">
      All connectors
    </BackLink>
  )
  if (!c) {
    return (
      <div className="space-y-3">
        {back}
        {all.isPending && (
          <p role="status" className="text-muted-foreground">
            Loading…
          </p>
        )}
        {all.isSuccess && <p role="alert">This connector does not exist, or it has no code.</p>}
        <FormError error={all.error} />
      </div>
    )
  }
  return (
    <div className="space-y-10">
      <div className="space-y-3">
        {back}
        <Section
          title={c.name}
          actions={
            <>
              {c.room && c.settings && (
                <Button size="sm" variant="outline" onClick={() => setAsking('settings')}>
                  Settings…
                </Button>
              )}
              {unlinked(c) && (
                <Button size="sm" variant="outline" onClick={() => setAsking('link')}>
                  Link a phone…
                </Button>
              )}
            </>
          }
        >
          <div>
            {c.room && <p className="text-[13px] text-muted-foreground">In #{c.room.slug}</p>}
            <ConnectorState key={all.dataUpdatedAt} source={c} />
          </div>
        </Section>
      </div>
      {c.room ? (
        <>
          <BotRun id={c.id} kind="connector" online={connected(c, all.dataUpdatedAt)} />
          <BotPages bot={c.id} kind="connector" />
          <BotSetup bot={c.id} kind="connector" />
        </>
      ) : (
        <p>It is in a private channel that you are not in, so you may only remove it.</p>
      )}
      {asking === 'settings' && <ConnectorSettings source={c} onClose={close} />}
      {asking === 'link' && <LinkPhone source={c} onClose={close} />}
    </div>
  )
}
