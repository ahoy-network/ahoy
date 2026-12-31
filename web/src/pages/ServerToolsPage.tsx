import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { AddTools } from '@/components/AddTools'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Section } from '@/components/Section'
import { ToolSignIn } from '@/components/ToolSignIn'
import { Button } from '@/components/ui/button'
import { Menu } from '@/components/ui/menu'
import { fetchServerTools, removeServerTool, type ServerTool } from '@/lib/api'
import { needs, serverToolsKey, together } from '@/lib/tools'

/** What the bots of the server may be given, for whoever administers it. */
export function ServerToolsPage() {
  const client = useQueryClient()
  const tools = useQuery({ queryKey: serverToolsKey, queryFn: fetchServerTools })
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<ServerTool>()
  const [setting, setSetting] = useState<ServerTool>()
  const remove = useMutation({
    mutationFn: (id: string) => removeServerTool(id),
    onSuccess: () => {
      setRemoving(undefined)
      return client.invalidateQueries({ queryKey: serverToolsKey })
    },
  })
  const close = () => {
    setRemoving(undefined)
    remove.reset()
  }
  return (
    <Section
      title="Tools"
      about="What the bots of this server may be given, such as your issues or your documents. Whoever is in charge of a bot chooses which of these it uses, and with which access."
      actions={
        <Button size="sm" onClick={() => setAdding(true)}>
          Add tools
        </Button>
      }
    >
      {tools.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {tools.data?.length === 0 && <p className="text-muted-foreground">There are none yet.</p>}
      {!!tools.data?.length && (
        <Rows label="Tools">
          {tools.data.map((t) => (
            <Row
              key={t.id}
              title={t.title}
              hint={
                <>
                  {t.about}
                  <br />
                  {[needs(t), t.bots.length > 0 ? `Used by ${together(t.bots)}` : 'No bot uses it yet', t.sign_in === 'app' && !t.app_id && 'Its sign-in is not set up', !t.reviewed && `Your own, at ${t.host}`].filter(Boolean).join(' · ')}
                </>
              }
            >
              <Menu
                label={`More about ${t.title}`} items={[
                  ...(t.sign_in === 'app' ? [{ label: 'Set up its sign-in…', onSelect: () => setSetting(t) }] : []),
                  { label: 'Remove…', danger: true, onSelect: () => setRemoving(t) },
                ]}
              />
            </Row>
          ))}
        </Rows>
      )}
      <FormError error={tools.error} />
      {adding && <AddTools have={tools.data ?? []} onClose={() => setAdding(false)} />}
      {setting && <ToolSignIn tool={setting} onClose={() => setSetting(undefined)} />}
      {removing && (
        <ConfirmDialog
          title={`Remove ${removing.title}?`}
          action="Remove"
          danger
          pending={remove.isPending}
          error={remove.error}
          onConfirm={() => remove.mutate(removing.id)}
          onClose={close}
        >
          {removing.bots.length > 0 ? `${together(removing.bots)} can no longer use it, and the access saved for it is deleted.` : 'No bot uses it.'}
        </ConfirmDialog>
      )}
    </Section>
  )
}
