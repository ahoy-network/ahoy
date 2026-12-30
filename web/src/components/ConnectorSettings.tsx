import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { SettingField } from '@/components/SettingField'
import { Button } from '@/components/ui/button'
import { configureConnector, fetchConnectorSettings, type ConnectorSettings as Settings, type ServerConnector } from '@/lib/api'
import { shownSettings } from '@/lib/settings'

/** How often to ask whether the connector took a change. */
const EVERY = 2000

/** What a connector lets an administrator change. */
export function ConnectorSettings({ source, onClose }: { source: ServerConnector; onClose: () => void }) {
  const client = useQueryClient()
  const form = useId()
  const queryKey = ['connector-settings', source.id]
  const settings = useQuery({
    queryKey,
    queryFn: () => fetchConnectorSettings(source.id),
    refetchInterval: (q) => (q.state.data?.taken === false ? EVERY : false),
    gcTime: 0,
  })
  const [drafts, setDrafts] = useState<Record<string, string | null>>({})
  const now = settings.data
  const save = useMutation({
    mutationFn: async () => {
      // One on its way would bring what there was before.
      await client.cancelQueries({ queryKey })
      // Another version of the connector may have come meanwhile, without some of them.
      return configureConnector(source.id, Object.fromEntries(Object.entries(drafts).filter(([id]) => now?.settings.some((s) => s.id === id))))
    },
    onSuccess: (s) => {
      setDrafts({})
      client.setQueryData(queryKey, s)
    },
  })
  const changed = Object.keys(drafts).length > 0
  return (
    <Dialog
      title={`Settings of ${source.name}`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            {changed ? 'Cancel' : 'Close'}
          </Button>
          <Button type="submit" form={form} disabled={!changed || save.isPending}>
            {save.isPending ? 'Saving…' : 'Save'}
          </Button>
        </>
      }
    >
      {settings.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {now && (
        <form
          id={form}
          aria-label="Settings"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate()
          }}
        >
          <fieldset disabled={save.isPending} className="min-w-0 space-y-4">
            {source.room && (
              <p className="text-muted-foreground">
                Everything it brings appears in #{source.room.slug}, where everyone in the channel can read it{source.agents.length > 0 && ' and its agent can answer'}.
              </p>
            )}
            {shownSettings(now.settings, drafts).map((s) => (
              <SettingField
                key={s.id}
                setting={s}
                needs={s.missing && !drafts[s.id] ? 'The connector needs this to work.' : undefined}
                problem={s.problem}
                draft={drafts[s.id]}
                onChange={(v) =>
                  setDrafts((was) => {
                    const rest = Object.fromEntries(Object.entries(was).filter(([id]) => id !== s.id))
                    return v === undefined ? rest : { ...rest, [s.id]: v }
                  })
                }
              />
            ))}
          </fieldset>
          {!changed && (
            <p role="status" className="mt-4 text-[13px] text-muted-foreground">
              {standing(now)}
            </p>
          )}
        </form>
      )}
      <FormError error={save.error ?? settings.error} />
    </Dialog>
  )
}

function standing(s: Settings) {
  if (s.taken) return 'The connector is using these settings.'
  return s.connected ? 'Saved. Waiting for the connector to take them…' : 'The connector is not running. It takes them when it starts.'
}
