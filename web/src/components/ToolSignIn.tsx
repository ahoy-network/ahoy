import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { CopyLink } from '@/components/CopyLink'
import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { registerToolApp, type ServerTool } from '@/lib/api'
import { serverToolsKey } from '@/lib/tools'

/** Keeps the app with which people sign in to a service that does not let Ahoy register by itself. */
export function ToolSignIn({ tool: t, onClose }: { tool: ServerTool; onClose: () => void }) {
  const client = useQueryClient()
  const form = useId()
  const [id, setID] = useState(t.app_id)
  const [secret, setSecret] = useState('')
  const save = useMutation({
    mutationFn: () => registerToolApp(t.id, { id: id.trim(), secret: secret.trim() }),
    onSuccess: () => {
      onClose()
      return client.invalidateQueries({ queryKey: serverToolsKey })
    },
  })
  return (
    <Dialog
      title={`Sign-in of ${t.title}`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" form={form} disabled={!id.trim() || !secret.trim() || save.isPending}>
            Save
          </Button>
        </>
      }
    >
      <p>{t.title} only lets in the apps that someone registered. Do it once, and whoever is in charge of a bot can sign in with an account.</p>
      <div className="space-y-2">
        <p>1. Create an OAuth app in {t.title}, with this address to come back to:</p>
        <CopyLink url={t.redirect} label="Address to come back to" />
      </div>
      <form
        id={form}
        aria-label="App"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <p>2. Copy here what it gives you:</p>
        <Field label="Client ID">{(p) => <Input {...p} autoComplete="off" spellCheck={false} value={id} onChange={(e) => setID(e.target.value)} />}</Field>
        <Field label="Client secret" hint="Ahoy keeps it encrypted and does not show it again.">
          {(p) => <Input {...p} type="password" autoComplete="new-password" value={secret} onChange={(e) => setSecret(e.target.value)} />}
        </Field>
      </form>
      <FormError error={save.error} />
    </Dialog>
  )
}
