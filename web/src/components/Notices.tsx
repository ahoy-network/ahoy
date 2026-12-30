import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { AddConnector } from '@/components/AddConnector'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ConnectorAgents } from '@/components/ConnectorAgents'
import { ConnectorState } from '@/components/ConnectorState'
import { FormError } from '@/components/Field'
import { PagedList } from '@/components/PagedList'
import { ReadingDialog } from '@/components/Recipes'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { adoptNoticeSource, fetchNoticeSources, removeNoticeSource, type NoticeSource, type Room } from '@/lib/api'
import { usePaged } from '@/lib/paged'
import { Permission } from '@/lib/permissions'

/** The connectors that write in a room, for who manages it. */
export function Notices({ room }: { room: Room }) {
  const { can } = useAuth()
  const queryKey = ['rooms', room.id, 'notices']
  const sources = usePaged(queryKey, (offset) => fetchNoticeSources(room.id, offset))
  const [adding, setAdding] = useState(false)
  return (
    <Section
      title="Connectors"
      about={
        <>
          What other systems, and people outside, write in this channel. Give one to an agent for it to read that and, if you want, to answer. Those that talk with
          people, as WhatsApp does, are added in{' '}
          {can(Permission.AdminAccess) ? (
            <Link to="/admin/connectors" className="text-link underline-offset-4 hover:underline">
              the settings of the server
            </Link>
          ) : (
            'the settings of the server, by an administrator'
          )}
          .
        </>
      }
      actions={
        <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
          Add a connector…
        </Button>
      }
    >
      <PagedList query={sources} label="Connectors" empty="None yet.">
        {(source) => <Entry room={room} source={source} queryKey={queryKey} />}
      </PagedList>
      {adding && <AddConnector room={room} queryKey={queryKey} onClose={() => setAdding(false)} />}
    </Section>
  )
}

function Entry({ room, source, queryKey }: { room: Room; source: NoticeSource; queryKey: string[] }) {
  const client = useQueryClient()
  const settle = { onSuccess: () => client.invalidateQueries({ queryKey }) }
  const remove = useMutation({ mutationFn: () => removeNoticeSource(room.id, source.id), ...settle })
  const adopt = useMutation({ mutationFn: () => adoptNoticeSource(room.id, source.id), ...settle })
  const [reading, setReading] = useState(false)
  return (
    <>
      <div className="min-w-0">
        <p className="truncate font-medium">{source.name}</p>
        <ConnectorState source={source} />
        {source.silent && (
          <p className="text-[13px] text-attention">
            It cannot write: {source.by || 'who added it'} is no longer in this channel. Take charge of it so that it goes on.
          </p>
        )}
        <FormError error={remove.error ?? adopt.error} />
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        {source.silent && (
          <Button size="sm" variant="outline" disabled={adopt.isPending} onClick={() => adopt.mutate()}>
            Take charge
          </Button>
        )}
        {source.recipe && (
          <Button size="sm" variant="outline" aria-label={`Change ${source.name}`} onClick={() => setReading(true)}>
            Change…
          </Button>
        )}
        {source.kind === 'hook' && (
          <ConfirmButton
            danger
            label="Remove"
            question={`Disconnect ${source.name}? Its address stops working.`}
            disabled={remove.isPending}
            onConfirm={() => remove.mutate()}
          />
        )}
      </div>
      <ConnectorAgents room={room} source={source} queryKey={queryKey} />
      {reading && source.recipe && (
        <ReadingDialog room={room} source={source} reading={source.recipe} queryKey={queryKey} onClose={() => setReading(false)} />
      )}
    </>
  )
}
