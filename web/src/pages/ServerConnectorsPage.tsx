import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { AddConnector } from '@/components/AddConnector'
import { ChannelField } from '@/components/ChannelField'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { ConnectorSettings } from '@/components/ConnectorSettings'
import { ConnectorState } from '@/components/ConnectorState'
import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { LinkPhone } from '@/components/LinkPhone'
import { MoveBot } from '@/components/MoveBot'
import { PagedList } from '@/components/PagedList'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Menu } from '@/components/ui/menu'
import { fetchBots, fetchServerConnectors, moveServerConnector, removeServerConnector, type ListedBot, type ServerConnector } from '@/lib/api'
import { botsKey, sayPlace, stateOf, useRunners } from '@/lib/bots'
import { connected, unlinked } from '@/lib/connectors'
import { usePaged } from '@/lib/paged'
import { cn } from '@/lib/utils'

const queryKey = ['admin', 'connectors']

/** Every connector of the server, for whoever administers it. */
export function ServerConnectorsPage() {
  const connectors = usePaged(queryKey, fetchServerConnectors)
  const runs = useQuery({ queryKey: botsKey, queryFn: fetchBots, refetchInterval: 10_000 })
  const [adding, setAdding] = useState(false)
  return (
    <Section
      title="Connectors"
      about="They bring to a channel what other systems, and people outside, write. Only administrators add those that talk with people. Which agent hears one, and what it may do, is chosen in the settings of its channel."
      actions={
        <Button size="sm" onClick={() => setAdding(true)}>
          Add a connector
        </Button>
      }
    >
      <PagedList query={connectors} label="Connectors" empty="There are no connectors yet.">
        {(c) => <Entry connector={c} run={runs.data?.find((r) => r.id === c.id)} looked={runs.dataUpdatedAt} />}
      </PagedList>
      <FormError error={runs.error} />
      {adding && <AddConnector queryKey={queryKey} onClose={() => setAdding(false)} />}
    </Section>
  )
}

/** `run` is of one with code, which Ahoy runs, as they were at `looked`; that is 0 until they are known. */
function Entry({ connector: c, run, looked }: { connector: ServerConnector; run?: ListedBot; looked: number }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const [asking, setAsking] = useState<'link' | 'settings' | 'move' | 'machine' | 'remove'>()
  const machines = useRunners().data
  const place = c.kind === 'app' && looked && machines ? sayPlace(run, machines, connected(c, looked)) : undefined
  const state = [run && stateOf(run, false), place].filter(Boolean).join(' · ')
  const close = () => setAsking(undefined)
  const done = () => {
    close()
    void client.invalidateQueries({ queryKey: ['workspaces', 'team'] })
    return client.invalidateQueries({ queryKey })
  }
  const remove = useMutation({ mutationFn: () => removeServerConnector(c.id), onSuccess: done })
  return (
    <>
      <div className="min-w-0">
        <p className="truncate">
          <span className="font-medium">{c.name}</span>
          <span className="text-muted-foreground">
            {' in '}
            {c.room ? (
              <Link to={`/rooms/${c.room.id}${c.room.manages ? '/settings' : ''}`} className="text-link underline-offset-4 hover:underline">
                #{c.room.slug}
              </Link>
            ) : (
              'a private channel'
            )}
          </span>
        </p>
        {state && <p className={cn('text-[13px]', run?.on && run.state === 'failed' ? 'text-attention' : 'text-muted-foreground')}>{state}</p>}
        <ConnectorState source={c} />
        {c.silent && (
          <p className="text-[13px] text-attention">
            It cannot write: {c.by || 'who added it'} is no longer in its channel. Someone who manages the channel has to take charge of it, in its settings.
          </p>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        {unlinked(c) && (
          <Button size="sm" variant="outline" aria-label={`Link a phone to ${c.name}`} onClick={() => setAsking('link')}>
            Link a phone…
          </Button>
        )}
        {c.room && c.settings === 'attention' && (
          <Button size="sm" variant="outline" aria-label={`Settings of ${c.name}`} onClick={() => setAsking('settings')}>
            Settings…
          </Button>
        )}
        <Menu
          label={`More about ${c.name}`}
          items={[
            ...(c.room && c.settings ? [{ label: 'Settings…', onSelect: () => setAsking('settings') }] : []),
            ...(c.room && c.kind === 'app' ? [{ label: run ? 'Its code' : 'Run it here', onSelect: () => void navigate(`/admin/connectors/${c.id}`) }] : []),
            ...(c.room ? [{ label: 'Move to another channel…', onSelect: () => setAsking('move') }] : []),
            ...(run && machines && machines.length > 1 ? [{ label: run.runner_id ? 'Move to another machine…' : 'Choose a machine…', onSelect: () => setAsking('machine') }] : []),
            { label: 'Remove…', danger: true, onSelect: () => setAsking('remove') },
          ]}
        />
      </div>
      {asking === 'link' && <LinkPhone source={c} onClose={() => void done()} />}
      {asking === 'settings' && <ConnectorSettings source={c} onClose={() => void done()} />}
      {asking === 'move' && <Move connector={c} onDone={done} onClose={close} />}
      {asking === 'machine' && run && machines && <MoveBot run={run} machines={machines} onDone={done} onClose={close} />}
      {asking === 'remove' && (
        <ConfirmDialog title={`Remove ${c.name}?`} action="Remove" danger pending={remove.isPending} error={remove.error} onConfirm={() => remove.mutate()} onClose={close}>
          Its {c.kind === 'app' ? 'key' : 'address'} stops working{c.waiting > 0 && ', and what waits to be sent never goes'}. {run && 'Its code, its settings and everything it saved are deleted. '}What it brought stays. This cannot be
          undone.
        </ConfirmDialog>
      )}
    </>
  )
}

function Move({ connector: c, onDone, onClose }: { connector: ServerConnector; onDone: () => unknown; onClose: () => void }) {
  const [to, setTo] = useState('')
  const move = useMutation({ mutationFn: () => moveServerConnector(c.id, to), onSuccess: onDone })
  return (
    <Dialog
      title={`Move ${c.name} to another channel`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!to || move.isPending} onClick={() => move.mutate()}>
            Move
          </Button>
        </>
      }
    >
      <ChannelField value={to} onChange={setTo} except={c.room?.id} hint="Everyone in it reads what the connector brings from then on." />
      <p>
        You are in charge of it from then on. What was said stays in the channel where it is, and nothing more is sent from there. The agents that heard it no longer
        do: choose who does in the other channel. Its {c.kind === 'app' ? 'key' : 'address'} stays{c.pairing?.state === 'done' && ', and so does its phone'}.
      </p>
      <FormError error={move.error} />
    </Dialog>
  )
}
