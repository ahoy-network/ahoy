import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { FormError } from '@/components/Field'
import { Row, Rows, Switch } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { fetchFileSpace, saveFilePolicy, type AgentFiles, type FilePolicy } from '@/lib/api'
import { fileKeys, sizeText, useFilePolicy } from '@/lib/files'

const MB = 2 ** 20
const GB = 2 ** 30
const SIZES = [10, 25, 50, 100, 250, 500, 1024].map((n) => n * MB)

const AGENTS: Record<AgentFiles, { label: string; hint: string }> = {
  free: { label: 'Without approval', hint: 'They send files on their own. Each person may ask for approval of theirs.' },
  ask: { label: 'With approval', hint: 'The owner of the agent looks at each file before it goes.' },
  none: { label: 'Not allowed', hint: 'No agent can send files.' },
}

/** What may be sent in the server, and how much room it has. */
export function FileRules() {
  const client = useQueryClient()
  const policy = useFilePolicy()
  const space = useQuery({ queryKey: fileKeys.space, queryFn: fetchFileSpace })
  const save = useMutation({
    mutationFn: saveFilePolicy,
    onSuccess: (saved) => client.setQueryData(fileKeys.policy, saved),
  })
  const p = policy.data
  const change = (patch: Partial<FilePolicy>) => p && save.mutate({ ...p, ...patch })
  const used = space.data?.used_bytes

  return (
    <section aria-labelledby="file-rules" className="space-y-3">
      <h2 id="file-rules" className="font-semibold">
        Files
      </h2>
      {p && (
        <Rows label="Files">
          <Row title="People" hint="They can send files in their messages.">
            <Switch
              label="People can send files"
              checked={p.people}
              disabled={save.isPending}
              onChange={(people) => change({ people })}
            />
          </Row>
          <Row title="Agents" hint={AGENTS[p.agents].hint}>
            <Select
              aria-label="Files of agents"
              value={p.agents}
              disabled={save.isPending}
              onChange={(e) => change({ agents: e.target.value as AgentFiles })}
            >
              {Object.entries(AGENTS).map(([rule, { label }]) => (
                <option key={rule} value={rule}>
                  {label}
                </option>
              ))}
            </Select>
          </Row>
          <Row title="Largest file" hint="For each file.">
            <Select
              aria-label="Largest file"
              value={p.max_bytes}
              disabled={save.isPending}
              onChange={(e) => change({ max_bytes: Number(e.target.value) })}
            >
              {[...new Set([...SIZES, p.max_bytes])]
                .sort((a, b) => a - b)
                .map((n) => (
                  <option key={n} value={n}>
                    {sizeText(n)}
                  </option>
                ))}
            </Select>
          </Row>
          <Row
            title="Space"
            hint={
              <>
                {used !== undefined && `${sizeText(used)} of ${sizeText(p.space_bytes)} in use. `}
                When it is full nothing is deleted: no new file can be sent.
              </>
            }
          >
            <Space key={p.space_bytes} bytes={p.space_bytes} busy={save.isPending} onSave={(space_bytes) => change({ space_bytes })} />
          </Row>
        </Rows>
      )}
      {used !== undefined && p && used >= p.space_bytes && (
        <p role="alert" className="text-sm text-destructive">
          The space is full. Give it more room, or delete messages with files.
        </p>
      )}
      <FormError error={save.error ?? policy.error ?? space.error} />
    </section>
  )
}

function Space({ bytes, busy, onSave }: { bytes: number; busy: boolean; onSave: (bytes: number) => void }) {
  const [text, setText] = useState(String(Math.round((bytes / GB) * 100) / 100))
  const [now] = useState(text)
  const wanted = Math.round(Number(text) * GB)
  return (
    <form
      className="flex items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (wanted > 0) onSave(wanted)
      }}
    >
      <Input
        type="number"
        min="0.01"
        step="any"
        aria-label="Space in GB"
        className="w-24"
        value={text}
        disabled={busy}
        onChange={(e) => setText(e.target.value)}
      />
      <span className="text-[13px] text-muted-foreground">GB</span>
      {text !== now && (
        <Button type="submit" size="sm" disabled={busy || !(wanted > 0)}>
          Save
        </Button>
      )}
    </form>
  )
}
