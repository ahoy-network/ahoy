import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { FormError } from '@/components/Field'
import { Row, Rows, SelectRow, SwitchRow } from '@/components/Rows'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { Option } from '@/components/ui/select'
import { fetchFileSpace, saveFilePolicy, type AgentFiles, type FilePolicy } from '@/lib/api'
import { fileKeys, sizeText, useFilePolicy } from '@/lib/files'

const MB = 2 ** 20
const GB = 2 ** 30
const SIZES = [10, 25, 50, 100, 250, 500, 1024].map((n) => n * MB)

const AGENTS: Option<AgentFiles>[] = [
  { value: 'free', label: 'Yes', hint: 'They send files on their own. Each person can be stricter with their agent.' },
  { value: 'ask', label: 'With approval', hint: 'The person approves each file that their agent sends to others.' },
  { value: 'none', label: 'No', hint: 'No agent can send files.' },
]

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
    <Section title="Files">
      {p && (
        <Rows label="Files">
          <SwitchRow
            title="People can send files"
            hint="In their messages, up to the size below."
            checked={p.people}
            disabled={save.isPending}
            onChange={(people) => change({ people })}
          />
          <SelectRow
            title="Agents can send files"
            value={p.agents}
            options={AGENTS}
            disabled={save.isPending}
            onChange={(agents) => change({ agents })}
          />
          <SelectRow
            title="Largest file"
            hint="Nobody can send a bigger one."
            value={p.max_bytes}
            options={[...new Set([...SIZES, p.max_bytes])].sort((a, b) => a - b).map((n) => ({ value: n, label: sizeText(n) }))}
            disabled={save.isPending}
            onChange={(max_bytes) => change({ max_bytes })}
          />
          <Row
            title="Total space"
            hint={
              <>
                {used !== undefined && `${sizeText(used)} of ${sizeText(p.space_bytes)} in use. `}
                When it is full, nobody can send files. Nothing is deleted.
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
    </Section>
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
