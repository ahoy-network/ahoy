import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { Dialog } from '@/components/Dialog'
import { Field, FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { addServerTool, fetchToolCatalog, readTool, type OfferedTool, type ServerTool } from '@/lib/api'
import { EXAMPLE, needs, serverToolsKey, toolCatalogKey } from '@/lib/tools'

/** Gives the server one of the tools that come with Ahoy, or one described with a server.json. */
export function AddTools({ have, onClose }: { have: ServerTool[]; onClose: () => void }) {
  const client = useQueryClient()
  const known = useQuery({ queryKey: toolCatalogKey, queryFn: fetchToolCatalog })
  const [text, setText] = useState<string>()
  const [found, setFound] = useState<OfferedTool>()
  const add = useMutation({
    mutationFn: addServerTool,
    onSuccess: () => {
      onClose()
      return client.invalidateQueries({ queryKey: serverToolsKey })
    },
  })
  const read = useMutation({ mutationFn: readTool, onSuccess: setFound })

  if (found && text !== undefined) {
    return (
      <Dialog
        title={`Add ${found.title}`}
        onClose={onClose}
        actions={
          <>
            <Button
              variant="ghost"
              onClick={() => {
                setFound(undefined)
                add.reset()
              }}
            >
              Back
            </Button>
            <Button disabled={add.isPending} onClick={() => add.mutate({ description: text })}>
              Add to the server
            </Button>
          </>
        }
      >
        <Rows label="What it says">
          <Row title={found.title} hint={found.about} />
          <Row title="Address" hint={found.host} />
          <Row title="Asks each bot for" hint={[found.sign_in && 'An account', ...found.asks.map(asked)].filter(Boolean).join('; ') || 'Nothing'} />
        </Rows>
        <p className="text-[13px] text-muted-foreground">
          Nobody at Ahoy has checked this one. Bots do what they read, and whoever runs it can change what it says. Add it only if you trust them.
        </p>
        <FormError error={add.error} />
      </Dialog>
    )
  }
  if (text !== undefined) {
    const write = (next: string) => {
      setText(next)
      read.reset()
    }
    return (
      <Dialog
        title="Add your own"
        onClose={onClose}
        actions={
          <>
            <Button variant="ghost" onClick={() => setText(undefined)}>
              Back
            </Button>
            <Button disabled={!text.trim() || read.isPending} onClick={() => read.mutate(text)}>
              Continue
            </Button>
          </>
        }
      >
        <Field
          label="server.json"
          hint="The file with which an MCP server describes itself. It is the same one of the public registry, so many have it already."
        >
          {(p) => <Textarea {...p} rows={11} spellCheck={false} className="font-mono text-xs" value={text} onChange={(e) => write(e.target.value)} />}
        </Field>
        <FormError error={read.error} />
        <Button variant="link" size="sm" className="px-0" onClick={() => write(EXAMPLE)}>
          Start from an example
        </Button>
      </Dialog>
    )
  }
  return (
    <Dialog title="Add tools" onClose={onClose}>
      {known.isPending && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      {known.data && (
        <Rows label="Ready to use">
          {known.data.map((k) => (
            <Row key={k.id} title={k.title} hint={`${k.about} ${needs(k)}.`}>
              {have.some((t) => t.name === k.name) ? (
                <span className="text-[13px] text-muted-foreground">Added</span>
              ) : (
                <Button size="sm" variant="outline" aria-label={`Add ${k.title}`} disabled={add.isPending} onClick={() => add.mutate({ known: k.id })}>
                  Add
                </Button>
              )}
            </Row>
          ))}
        </Rows>
      )}
      <FormError error={known.error ?? add.error} />
      <div className="space-y-2">
        <h3 className="text-[13px] font-medium">Another one</h3>
        <Rows label="Another one">
          <Row title="Add your own" hint="Any MCP server with a web address, described with a server.json.">
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                add.reset()
                setText('')
              }}
            >
              Add…
            </Button>
          </Row>
        </Rows>
      </div>
    </Dialog>
  )
}

const asked = (a: OfferedTool['asks'][number]) => [a.name, a.type === 'secret' && 'kept secret', !a.required && 'optional'].filter(Boolean).join(', ')
