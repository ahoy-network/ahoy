import { useQuery } from '@tanstack/react-query'
import { Search, X } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { Avatar } from '@/components/Avatar'
import { FormError } from '@/components/Field'
import { fetchJoinedRooms, fetchRooms } from '@/lib/api'
import { agentStatus, firstName, ownerName, presenceOf, useEveryone, useTeamAgents } from '@/lib/agents'
import { useOpenDM, type DMWith } from '@/lib/dm'
import { hereOf, seenText } from '@/lib/people'
import { useNarrow } from '@/lib/media'
import { Permission } from '@/lib/permissions'
import { nameOf, roomKeys } from '@/lib/rooms'
import { cn } from '@/lib/utils'

const SHOWN = 8

interface Hit {
  key: string
  name: string
  /** Also matched, never shown: handles and owners. */
  also: string
  lead: ReactNode
  status: string
  kind: string
  to: string | DMWith
}

/** "Go to": a person, an agent or a room, by name. Only what the caller may already see. */
export function CommandPalette({ onClose }: { onClose: () => void }) {
  const { me, can } = useAuth()
  const navigate = useNavigate()
  const narrow = useNarrow()
  const reads = can(Permission.RoomRead)
  const writes = can(Permission.MessageSend)
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState(0)
  const list = useRef<HTMLDivElement>(null)
  const people = useEveryone(reads)
  const agents = useTeamAgents(reads)
  const joined = useQuery({
    queryKey: roomKeys.joined,
    queryFn: fetchJoinedRooms,
    enabled: reads,
  })
  const others = useQuery({
    queryKey: [...roomKeys.list(false), 'first'],
    queryFn: () => fetchRooms(false),
    enabled: reads,
  })
  const open = useOpenDM(onClose)
  const user = me?.user.id ?? ''

  const hits: Hit[] = [
    ...(agents.data ?? [])
      .filter((a) => a.mine || writes)
      .map((a): Hit => {
        const owner = ownerName(a, people.data)
        return {
          key: `a:${a.id}`,
          name: a.name || a.handle,
          also: `${a.handle} ${owner}`,
          lead: <Avatar user={a.owner_id} agent={a.id} name={a.name || a.handle} kind="agent" size={20} presence={presenceOf(a)} />,
          status: agentStatus(a, owner).text,
          kind: a.bot ? 'Bot' : a.mine ? 'Your agent' : `${firstName(owner)}’s agent`,
          to: a.mine ? `/agents/${a.id}` : { workspace_id: a.id },
        }
      }),
    ...(joined.data ?? []).map((r) => roomHit(r, 'Channel')),
    ...(others.data?.items ?? []).map((r) => roomHit(r, 'Channel · not in it')),
    ...(writes ? (people.data ?? []) : [])
      .filter((p) => p.id !== user)
      .map((p): Hit => ({
        key: `p:${p.id}`,
        name: nameOf(p),
        also: p.handle,
        lead: <Avatar user={p.id} name={nameOf(p)} size={20} presence={hereOf(p)} />,
        status: seenText(p),
        kind: 'Person',
        to: { user_id: p.id },
      })),
  ]
  const q = query.trim().toLowerCase()
  const seen = new Set<string>()
  const found = hits
    .filter((h) => !seen.has(h.key) && !!seen.add(h.key) && (!q || `${h.name} ${h.also}`.toLowerCase().includes(q)))
    .slice(0, SHOWN)
  const at = Math.min(selected, Math.max(0, found.length - 1))

  const go = (hit?: Hit) => {
    if (!hit || open.isPending) return
    if (typeof hit.to === 'string') {
      onClose()
      void navigate(hit.to)
    } else open.mutate(hit.to)
  }

  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' })
  }, [at])

  return (
    <div
      data-search
      // An iPhone paints behind its clock with the colour of what is fixed at the top, without its transparency: on a
      // phone it is opaque.
      className="fixed inset-x-0 top-[var(--seen-from,0px)] z-50 flex h-[var(--seen,100%)] items-start justify-center bg-[oklch(.15_.005_265/.3)] px-3 pt-[14vh] pb-3 max-md:bg-sidebar max-md:pt-[calc(var(--above)+8px)] max-md:pr-[calc(env(safe-area-inset-right)+12px)] max-md:pl-[calc(env(safe-area-inset-left)+12px)]"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div
        role="dialog"
        aria-modal
        aria-label="Go to"
        className="flex max-h-full w-full max-w-[560px] flex-col overflow-hidden rounded-[10px] bg-raised shadow-overlay [--ring:var(--bg-raised)] max-md:h-full max-md:max-w-none max-md:rounded-none max-md:bg-transparent max-md:shadow-none max-md:[--face:1.5] max-md:[--ring:var(--bg-app)]"
      >
        {/* A phone has no Escape, and nothing beside this to press. */}
        <div className="flex shrink-0 items-center gap-2.5 border-b max-md:border-0 max-md:pb-2">
        <label className="flex min-w-0 flex-1 items-center gap-2.5 px-4 text-faint max-md:rounded-full max-md:bg-selected">
          <Search className="size-4 shrink-0" aria-hidden />
          <input
            autoFocus
            role="combobox"
            aria-expanded
            aria-controls="palette-results"
            aria-activedescendant={found[at] && `palette-${found[at].key}`}
            aria-label="Go to"
            placeholder={narrow ? 'Go to…' : 'Go to a person, agent or channel…'}
            className="h-[46px] min-w-0 flex-1 max-md:h-11 bg-transparent text-foreground outline-none placeholder:text-faint"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setSelected(0)
            }}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') setSelected(Math.min(at + 1, found.length - 1))
              else if (e.key === 'ArrowUp') setSelected(Math.max(at - 1, 0))
              else if (e.key === 'Enter') go(found[at])
              else if (e.key === 'Escape') onClose()
              else return
              e.preventDefault()
            }}
          />
        </label>
        <button
          type="button"
          aria-label="Close"
          className="grid size-11 shrink-0 place-items-center rounded-full bg-selected text-foreground active:opacity-60 md:hidden"
          onClick={onClose}
        >
          <X className="size-6" aria-hidden />
        </button>
        </div>
        <div
          ref={list}
          id="palette-results"
          role="listbox"
          aria-label="Results"
          className="max-h-[52vh] min-h-0 overflow-y-auto p-1.5 max-md:max-h-none max-md:flex-1 max-md:px-0"
        >
          {found.map((h, i) => (
            <div
              key={h.key}
              id={`palette-${h.key}`}
              role="option"
              aria-selected={i === at}
              className={cn(
                'flex h-9 cursor-pointer items-center gap-2.5 rounded-md px-2.5 text-[13px] text-muted-foreground finger:h-11 max-md:h-12 max-md:gap-3 max-md:rounded-[10px]',
                i === at && 'bg-hover text-foreground',
              )}
              onMouseMove={() => i !== at && setSelected(i)}
              onClick={() => go(h)}
            >
              {h.lead}
              <span className="flex min-w-0 flex-1 items-baseline gap-2">
                <span className="max-w-[60%] shrink-0 truncate font-medium text-foreground">{h.name}</span>
                <span className="min-w-0 truncate text-faint">{h.status}</span>
              </span>
              <span className="shrink-0 text-xs text-faint">{h.kind}</span>
            </div>
          ))}
          {found.length === 0 && <p className="p-3 text-sm text-muted-foreground">Nothing by that name.</p>}
          <div className="px-2.5">
            <FormError error={open.error} />
          </div>
        </div>
      </div>
    </div>
  )
}

function roomHit(r: { id: string; slug: string; name: string; topic: string }, kind: string): Hit {
  return {
    key: `r:${r.id}`,
    name: `#${r.slug}`,
    also: r.name,
    lead: (
      <span aria-hidden className="grid size-5 shrink-0 place-items-center text-[15px] text-faint max-md:size-[30px] max-md:text-lg">
        #
      </span>
    ),
    status: r.topic || r.name,
    kind,
    to: `/rooms/${r.id}`,
  }
}
