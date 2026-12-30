import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'

import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { connectorZipUrl, fetchConnectorCatalog, fetchRecipes, type KnownConnector, type Recipe } from '@/lib/api'

/** What to add: one that comes with Ahoy, or one of your own. */
export type Choice =
  | { kind: 'known'; connector: KnownConnector }
  | { kind: 'recipe'; recipe: Recipe }
  | { kind: 'zip' }
  | { kind: 'hook' }
  | { kind: 'app' }

const SOURCE = 'https://github.com/ahoy-network/ahoy/blob/main'

const sentence = (text: string) => (/[.!?]$/.test(text) ? text : `${text}.`)

const link = 'text-link underline-offset-4 hover:underline'

/** The first step of adding a connector. In a channel there are only those that send notices. */
export function ChooseConnector({ inChannel, onChoose, onClose }: { inChannel: boolean; onChoose: (choice: Choice) => void; onClose: () => void }) {
  const recipes = useQuery({ queryKey: ['recipes'], queryFn: fetchRecipes, staleTime: Infinity })
  const coded = useQuery({ queryKey: ['catalog', 'connectors'], queryFn: fetchConnectorCatalog, staleTime: Infinity, enabled: !inChannel })
  const known = (c: KnownConnector) => (
    <Entry
      key={c.id}
      name={c.name}
      about={c.example ? `An example to start from. ${sentence(c.about)}` : sentence(c.about)}
      code={`${SOURCE}/connectors/${c.id}`}
      zip={connectorZipUrl(c.id)}
      onAdd={() => onChoose({ kind: 'known', connector: c })}
    />
  )
  return (
    <Dialog title="Add a connector" onClose={onClose}>
      {(recipes.isPending || (!inChannel && coded.isPending)) && (
        <p role="status" className="text-muted-foreground">
          Loading…
        </p>
      )}
      <Rows label="Ready to use">
        {coded.data?.filter((c) => !c.example).map(known)}
        {recipes.data?.map((r) => (
          <Entry
            key={r.id}
            name={r.name}
            about={sentence(r.about)}
            code={`${SOURCE}/server/internal/notice/recipes/${r.id}.yaml`}
            onAdd={() => onChoose({ kind: 'recipe', recipe: r })}
          />
        ))}
        {coded.data?.filter((c) => c.example).map(known)}
      </Rows>
      <FormError error={recipes.error ?? coded.error} />
      <div className="space-y-2">
        <div className="flex items-baseline justify-between gap-3 text-[13px]">
          <h3 className="font-medium">{inChannel ? 'Another service' : 'Make your own'}</h3>
          {!inChannel && (
            <a href={`${SOURCE}/docs/integrations/connectors.md`} target="_blank" rel="noreferrer" className={link}>
              How to write one
            </a>
          )}
        </div>
        <Rows label={inChannel ? 'Another service' : 'Make your own'}>
          {!inChannel && (
            <Row title="Upload a zip" hint="A connector with its code. It runs on a machine of this server.">
              <Button size="sm" variant="outline" onClick={() => onChoose({ kind: 'zip' })}>
                Upload…
              </Button>
            </Row>
          )}
          <Row title="Webhook address" hint="For a service that can send webhooks, such as a monitor or a form. What it sends is posted in the channel.">
            <Button size="sm" variant="outline" onClick={() => onChoose({ kind: 'hook' })}>
              Get an address…
            </Button>
          </Row>
          {!inChannel && (
            <Row title="Run it yourself" hint="Your program runs wherever you want, and connects to Ahoy with a key.">
              <Button size="sm" variant="outline" onClick={() => onChoose({ kind: 'app' })}>
                Get a key…
              </Button>
            </Row>
          )}
        </Rows>
      </div>
    </Dialog>
  )
}

function Entry({ name, about, code, zip, onAdd }: { name: string; about: string; code: string; zip?: string; onAdd: () => void }) {
  const hint: ReactNode = (
    <>
      {about}
      <span className="mt-1 flex gap-3">
        <a href={code} target="_blank" rel="noreferrer" aria-label={`See the code of ${name}`} className={link}>
          See the code
        </a>
        {zip && (
          <a href={zip} download aria-label={`Download ${name}`} className={link}>
            Download
          </a>
        )}
      </span>
    </>
  )
  return (
    <Row title={name} hint={hint}>
      <Button size="sm" variant="outline" aria-label={`Add ${name}`} onClick={onAdd}>
        Add
      </Button>
    </Row>
  )
}
