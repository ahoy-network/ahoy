import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'

import { Dialog } from '@/components/Dialog'
import { FormError } from '@/components/Field'
import { Row, Rows } from '@/components/Rows'
import { Button } from '@/components/ui/button'
import { Menu } from '@/components/ui/menu'
import { Select } from '@/components/ui/select'
import { setBotToolRules, type BotTool, type ToolAction, type ToolMode, type ToolPermit, type Workspace } from '@/lib/api'
import { botToolsKey, MODES, nameOfAction } from '@/lib/tools'
import { cn } from '@/lib/utils'

/** What a bot may do with a tool in general, one of three. */
export function ChooseMode({ bot, tool, titled, value, onChange }: { bot: string; tool: string; /** The dialog says it already. */ titled?: boolean; value: ToolMode; onChange: (mode: ToolMode) => void }) {
  const name = useId()
  return (
    <fieldset className="min-w-0 space-y-2">
      <legend className={titled ? 'sr-only' : 'mb-2 font-medium'}>
        What can {bot} do in {tool}?
      </legend>
      {MODES.map((m) => (
        <label
          key={m.value}
          className={cn('flex cursor-pointer gap-3 rounded-lg border px-3.5 py-2.5 hover:bg-hover', m.value === value && 'border-ring bg-hover')}
        >
          <input type="radio" name={name} className="mt-1 size-4 shrink-0 accent-primary" checked={m.value === value} onChange={() => onChange(m.value)} />
          <span className="min-w-0">
            <span className="block font-medium">{m.label}</span>
            <span className="block text-[13px] text-muted-foreground">{m.hint(bot)}</span>
          </span>
        </label>
      ))}
    </fieldset>
  )
}

const PERMITS: { value: ToolPermit; label: string }[] = [
  { value: 'free', label: 'On its own' },
  { value: 'ask', label: 'Ask me' },
  { value: 'never', label: 'Never' },
]

const KINDS: Record<ToolAction['kind'], string> = { read: 'It only reads', change: 'It changes something', delete: 'It deletes, or cannot be undone' }

/** What a bot may do with a tool it has: in general, and the actions that are different. */
export function ToolRules({ bot, tool: t, onClose }: { bot: Pick<Workspace, 'id' | 'name'>; tool: BotTool; onClose: () => void }) {
  const client = useQueryClient()
  const [mode, setMode] = useState(t.mode || 'ask')
  const [exceptions, setExceptions] = useState(t.exceptions)
  const [adding, setAdding] = useState(false)
  const save = useMutation({
    // Only what changed here: an approval may have added an exception meanwhile.
    mutationFn: () => {
      const names = new Set([...Object.keys(t.exceptions), ...Object.keys(exceptions)])
      const changed = [...names].filter((n) => t.exceptions[n] !== exceptions[n]).map((n) => [n, exceptions[n] ?? null] as const)
      return setBotToolRules(bot.id, t.id, { mode: mode === t.mode ? undefined : mode, exceptions: Object.fromEntries(changed) })
    },
    onSuccess: () => {
      onClose()
      return client.invalidateQueries({ queryKey: botToolsKey(bot.id) })
    },
  })
  const actionOf = (name: string): ToolAction => t.actions.find((a) => a.name === name) ?? { name, title: '', kind: 'change' }
  const chosen = Object.keys(exceptions).sort((a, b) => nameOfAction(actionOf(a)).localeCompare(nameOfAction(actionOf(b))))
  const left = t.actions.filter((a) => !(a.name in exceptions))
  const set = (name: string, permit: ToolPermit) => setExceptions((was) => ({ ...was, [name]: permit }))
  return (
    <Dialog
      title={`What ${bot.name} may do in ${t.title}`}
      onClose={onClose}
      actions={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={save.isPending} onClick={() => save.mutate()}>
            Save
          </Button>
        </>
      }
    >
      <ChooseMode titled bot={bot.name} tool={t.title} value={mode} onChange={setMode} />
      {!t.reviewed && mode !== 'free' && (
        <p className="text-[13px] text-muted-foreground">Nobody at Ahoy has checked {t.title}, so {bot.name} asks also before what it says that only reads.</p>
      )}
      <div className="space-y-2">
        <p className="font-medium">Exceptions</p>
        {chosen.length > 0 && (
          <Rows label="Exceptions">
            {chosen.map((name) => (
              <Row key={name} title={nameOfAction(actionOf(name))} hint={KINDS[actionOf(name).kind]}>
                <Select
                  aria-label={nameOfAction(actionOf(name))}
                  className="w-36"
                  value={exceptions[name]}
                  options={PERMITS}
                  onChange={(permit) => set(name, permit)}
                />
                <Menu
                  label={`More about ${nameOfAction(actionOf(name))}`}
                  items={[{ label: 'Remove the exception', onSelect: () => setExceptions((was) => Object.fromEntries(Object.entries(was).filter(([n]) => n !== name))) }]}
                />
              </Row>
            ))}
          </Rows>
        )}
        {adding ? (
          <Select
            aria-label="Action"
            className="w-full"
            value={undefined}
            placeholder="Choose what it does…"
            options={left.map((a) => ({ value: a.name, label: nameOfAction(a), hint: KINDS[a.kind], also: a.name }))}
            onChange={(name) => {
              // What asks is let, and what it does by itself asks.
              set(name, mode === 'free' || actionOf(name).kind === 'read' ? 'ask' : mode === 'ask' && actionOf(name).kind === 'change' ? 'free' : 'ask')
              setAdding(false)
            }}
          />
        ) : left.length > 0 ? (
          <Button variant="outline" size="sm" onClick={() => setAdding(true)}>
            Add an exception
          </Button>
        ) : (
          t.actions.length === 0 && <p className="text-[13px] text-muted-foreground">Once {bot.name} has tried {t.title}, you choose here among what it can do.</p>
        )}
      </div>
      <FormError error={save.error} />
    </Dialog>
  )
}
