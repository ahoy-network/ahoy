import {
  Bell,
  Check,
  ChevronRight,
  CircleAlert,
  CircleX,
  Clock,
  Info,
  Loader,
  Lock,
  Square,
  Wrench,
} from 'lucide-react'
import { useDeferredValue, useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'

import { AgentBadge, Avatar } from '@/components/Avatar'
import { Ask, ConnectAgent } from '@/components/ConnectAgent'
import { Markdown } from '@/components/Markdown'
import type { TeamAgent } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { lasted, toolName, type Doing, type Session, type SessionEntry, type SessionRow } from '@/lib/session'
import { cn } from '@/lib/utils'

const clock = new Intl.DateTimeFormat(undefined, { timeStyle: 'short' })
const full = new Intl.DateTimeFormat(undefined, { dateStyle: 'full', timeStyle: 'short' })

/** Whose session it is. */
export interface Speakers {
  me: string
  /** The caller's name. */
  name: string
  agent: string
  /** The agent's workspace. */
  workspace: string
  /** Whether it is in the middle of something: a tool of a session that broke never ends. */
  busy: boolean
}

type EntryRow = Extract<SessionRow, { kind: 'entry' | 'tools' }>

/** Something that happened in the agent's own program. */
export function SessionItem({ row, follows, who }: { row: EntryRow; follows: boolean; who: Speakers }) {
  if (row.kind === 'tools') {
    return (
      <By who={who} agent at={row.at} follows={follows}>
        <Tools tools={row.tools} busy={who.busy} />
      </By>
    )
  }
  const e = row.entry
  switch (e.kind) {
    case 'said':
      return (
        <By who={who} at={e.at} follows={follows}>
          {e.text && <Markdown text={e.text} />}
          {!!e.images && (
            <p className="text-[13px] text-muted-foreground">
              {e.images === 1 ? 'With an image' : `With ${e.images} images`}
            </p>
          )}
          <Cut entry={e} />
        </By>
      )
    case 'answer':
      return (
        <By who={who} agent at={e.at} follows={follows}>
          <Markdown text={e.text ?? ''} />
          <Cut entry={e} />
        </By>
      )
    case 'woken':
      return (
        <Event icon={<Bell />} at={e.at}>
          Woken by a message in Ahoy
        </Event>
      )
    case 'end':
      return <End entry={e} />
    default:
      return (
        <Event icon={<Info />} at={e.at}>
          {e.text}
        </Event>
      )
  }
}

/** What the agent is writing at the moment. */
export function Writing({ text, follows, who }: { text: string; follows: boolean; who: Speakers }) {
  // It changes many times a second: what one does meanwhile goes first.
  const late = useDeferredValue(text)
  return (
    <By who={who} agent follows={follows}>
      <Markdown text={late} />
    </By>
  )
}

function By({
  who,
  agent,
  at,
  follows,
  children,
}: {
  who: Speakers
  agent?: boolean
  at?: string
  follows: boolean
  children: ReactNode
}) {
  const date = at ? new Date(at) : undefined
  const time = (className: string) =>
    date && (
      <time dateTime={at} title={full.format(date)} className={cn('shrink-0 tabular-nums', className)}>
        {clock.format(date)}
      </time>
    )
  return (
    <li className={cn('group flex gap-2.5 px-5 py-1', !follows && 'mt-2.5')}>
      {follows ? (
        <span className="flex h-5 w-[calc(32px*var(--face,1))] shrink-0 justify-end whitespace-nowrap">{time('text-[11px] text-transparent group-hover:text-faint')}</span>
      ) : (
        <Avatar user={who.me} agent={who.workspace} name={agent ? who.agent : who.name} kind={agent ? 'agent' : 'person'} />
      )}
      <div className="min-w-0 flex-1 space-y-1">
        {!follows && (
          <p className="flex flex-wrap items-baseline gap-x-1.5">
            <span className="truncate font-semibold">{agent ? who.agent : 'You'}</span>
            {agent && <AgentBadge owner="you" mine />}
            {time('text-xs text-faint')}
          </p>
        )}
        {children}
      </div>
    </li>
  )
}

function Cut({ entry }: { entry: SessionEntry }) {
  if (!entry.cut) return null
  return <p className="text-[13px] text-muted-foreground">It goes on in its own program.</p>
}

function Event({ icon, at, tone, children }: { icon: ReactNode; at: string; tone?: string; children: ReactNode }) {
  return (
    <li
      className={cn(
        'flex items-start gap-2 py-1.5 pr-5 pl-[calc(30px+32px*var(--face,1))] text-[13px] text-muted-foreground [&>svg]:mt-0.5 [&>svg]:size-3.5 [&>svg]:shrink-0',
        tone,
      )}
    >
      {icon}
      <p className="min-w-0 break-words">
        {children}{' '}
        <time dateTime={at} title={full.format(new Date(at))} className="ml-1 text-xs text-faint tabular-nums">
          {clock.format(new Date(at))}
        </time>
      </p>
    </li>
  )
}

function End({ entry: e }: { entry: SessionEntry }) {
  const time = e.ms ? ` · ${lasted(e.ms)}` : ''
  if (e.state === 'failed') {
    return (
      <Event icon={<CircleAlert />} at={e.at} tone="text-destructive">
        It stopped with an error{e.text ? `: ${e.text}` : ''}
      </Event>
    )
  }
  if (e.state === 'stopped') {
    return (
      <Event icon={<Square />} at={e.at}>
        You stopped it{time}
      </Event>
    )
  }
  return (
    <Event icon={<Check />} at={e.at}>
      Finished{time}
    </Event>
  )
}

function Tools({ tools, busy }: { tools: SessionEntry[]; busy: boolean }) {
  const [opened, setOpened] = useState<boolean>()
  if (tools.length === 1) {
    return (
      <ul>
        <Tool tool={tools[0]!} busy={busy} />
      </ul>
    )
  }
  const running = busy && tools.some((t) => t.state === 'running')
  const failed = tools.filter((t) => t.state === 'failed')
  const open = opened ?? running
  // One that failed shows without opening the rest.
  const shown = open ? tools : failed
  const total = tools.reduce((sum, t) => sum + (t.ms ?? 0), 0)
  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpened(!open)}
        className="-ml-1 flex items-center gap-1.5 rounded-md px-1 py-0.5 text-[13px] text-muted-foreground hover:bg-hover"
      >
        <ChevronRight aria-hidden className={cn('size-3.5 transition-transform', open && 'rotate-90')} />
        {running ? 'Using' : 'Used'} {tools.length} tools
        {failed.length > 0 && (
          <>
            {' · '}
            <span className="text-destructive">{failed.length} failed</span>
          </>
        )}
        {!running && total >= 100 && ` · ${lasted(total)}`}
      </button>
      {shown.length > 0 && (
        <ul className="ml-1.5 border-l pl-3">
          {shown.map((t) => (
            <Tool key={t.id} tool={t} busy={busy} />
          ))}
        </ul>
      )}
    </div>
  )
}

function Tool({ tool: t, busy }: { tool: SessionEntry; busy: boolean }) {
  const state = t.state === 'running' && !busy ? 'stopped' : t.state
  return (
    <li className="flex items-center gap-2 py-0.5 text-[13px]">
      <Wrench aria-hidden className="size-3.5 shrink-0 text-faint" />
      <span className="min-w-0 truncate">
        <span className="font-medium">{toolName(t.tool)}</span> <span className="text-muted-foreground">{t.text}</span>
      </span>
      <span className="ml-auto flex shrink-0 items-center gap-1 text-xs text-faint tabular-nums">
        {!!t.ms && t.ms >= 100 && state !== 'running' && lasted(t.ms)}
        {state === 'running' && <Loader aria-label="Running" className="size-3.5 motion-safe:animate-spin" />}
        {state === 'done' && <Check aria-label="Done" className="size-3.5" />}
        {state === 'failed' && <CircleX aria-label="Failed" className="size-3.5 text-destructive" />}
        {state === 'stopped' && <Square aria-label="Stopped" className="size-3" />}
      </span>
    </li>
  )
}

/** What the session is, before what is loaded of it. */
export function SessionStart({ title }: { title: string }) {
  return (
    <p className="flex items-center gap-2 px-5 pt-5 pb-2 text-[13px] text-muted-foreground">
      <Lock aria-hidden className="size-3.5 shrink-0" />
      <span className="min-w-0 break-words">
        {title ? `Session “${title}” on your machine.` : 'The session on your machine.'} Only you see it.
      </span>
    </p>
  )
}

const code = 'rounded bg-sunk px-1 py-0.5 font-mono text-[0.88em]'

/** Why the session of one of the caller's agents does not show, or that it is being asked for. */
export function NoSession({ agent, session }: { agent: TeamAgent; session: Session }) {
  const s = agent.session
  if (!s?.online) return <Connect agent={agent} />
  let title: string
  let text: ReactNode
  if (agent.show_session === false) {
    title = 'Its session is turned off'
    text = (
      <>
        Turn it on in{' '}
        <Link to={`/agents/${agent.id}/settings`} className="text-link underline underline-offset-2">
          its settings
        </Link>{' '}
        to see it here.
      </>
    )
  } else if (s.via !== 'machine') {
    title = 'Its session can’t be seen from here'
    text = `It connects ${s.via === 'app' ? 'from an app' : 'with a key'}, without the ahoy program.`
  } else if (session.status === 'off') {
    title = 'That machine does not show its sessions'
    text = (
      <>
        Run <code className={code}>ahoy setup --sessions</code> on it to change that.
      </>
    )
  } else if (session.status === 'unsupported') {
    title = 'Its session can’t be seen from here yet'
    text = `Ahoy can’t read the sessions of ${s.tool || 'this program'}.`
  } else if (session.status === 'unreadable') {
    title = 'Its session could not be read'
    text = (
      <>
        Run <code className={code}>ahoy setup</code> on that machine, open {s.tool || 'the program'} again and connect
        it.
      </>
    )
  } else if (session.status === 'silent') {
    title = 'Its machine did not answer'
    text = (
      <>
        Its <code className={code}>ahoy</code> program may be old. Update it, run{' '}
        <code className={code}>ahoy setup</code> and open {s.tool || 'the program'} again.
      </>
    )
  } else {
    return (
      <p role="status" className="px-5 py-4 text-muted-foreground">
        Asking your machine for the session…
      </p>
    )
  }
  return (
    <div className="mx-5 my-3 rounded-lg border px-4 py-3 text-[13px]">
      <p className="font-medium">{title}</p>
      <p className="text-muted-foreground">{text} What you write to it through Ahoy is below.</p>
    </div>
  )
}

/** How to connect an agent of the caller's that is offline. */
function Connect({ agent }: { agent: TeamAgent }) {
  const [more, setMore] = useState(false)
  const name = agent.name || agent.handle
  return (
    <section aria-label={`Connect ${name}`} className="mx-auto my-6 w-[min(440px,calc(100%-40px))] space-y-2.5">
      <h2 className="text-base font-semibold">Connect {name}</h2>
      <Ask agent={agent} />
      <Button variant="link" size="sm" className="px-0" onClick={() => setMore(true)}>
        Other ways
      </Button>
      {more && <ConnectAgent agent={agent} onClose={() => setMore(false)} />}
    </section>
  )
}

/** What the agent does this moment, over the box to write to it. */
export function DoingLine({ agent, session }: { agent: TeamAgent; session: Session }) {
  const state = agent.session?.state
  const running = session.entries.filter((e) => e.kind === 'tool' && e.state === 'running').at(-1)
  const now = nowOf(
    session.doing,
    state === 'working' || state === 'waiting' ? running : undefined,
    state === 'working',
  )
  if (state === 'waiting') {
    return (
      <Line
        icon={<Clock className="text-attention" />}
        tone="text-attention"
        text={`Needs you${running ? ` · ${describe(running)}` : ''}`}
      >
        Answer it in {agent.session?.tool || 'its own program'}
      </Line>
    )
  }
  if (!now) return null
  return <Line icon={<Loader className="motion-safe:animate-spin" />} text={now.text} since={now.since} />
}

const DOING = { thinking: 'Thinking', writing: 'Writing', compacting: 'Summing up the conversation' }
const describe = (t: SessionEntry) => [toolName(t.tool), t.text].filter(Boolean).join(': ')

function nowOf(
  doing: Doing,
  tool: SessionEntry | undefined,
  working: boolean,
): { text: string; since?: string } | null {
  if (doing.what) return { text: DOING[doing.what], since: doing.since }
  if (tool) return { text: describe(tool), since: tool.at }
  return working ? { text: 'Working' } : null
}

function Line({
  icon,
  text,
  since,
  tone,
  children,
}: {
  icon: ReactNode
  text: string
  since?: string
  tone?: string
  children?: ReactNode
}) {
  return (
    <p
      className={cn(
        'mx-1 mb-2 flex items-center gap-2 text-[13px] text-muted-foreground [&>svg]:size-3.5 [&>svg]:shrink-0',
        tone,
      )}
    >
      {icon}
      <span role="status" className="min-w-0 truncate">
        {text}
      </span>
      {since && <Since key={since} from={since} />}
      {children && <span className="ml-auto shrink-0 text-muted-foreground">{children}</span>}
    </p>
  )
}

export function Since({ from }: { from: string }) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const tick = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(tick)
  }, [])
  const seconds = Math.floor((now - Date.parse(from)) / 1000)
  return (
    <span aria-hidden className="shrink-0 text-faint tabular-nums">
      {lasted(seconds * 1000)}
    </span>
  )
}
