import { Check, ChevronLeft, ChevronRight, CircleAlert, CircleX, Info, Lightbulb, Loader, Lock, Square, Wrench } from 'lucide-react'
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { Since } from '@/components/conversation/SessionItems'
import { Markdown } from '@/components/Markdown'
import { BackLink } from '@/components/BackLink'
import { Button } from '@/components/ui/button'
import { ago } from '@/lib/agents'
import type { TeamAgent, Workspace } from '@/lib/api'
import { useNarrow } from '@/lib/media'
import { lasted, toolName, useSession, type SessionEntry, type SessionView, type Talk } from '@/lib/session'
import { cn } from '@/lib/utils'

const clock = new Intl.DateTimeFormat(undefined, { timeStyle: 'short' })
const full = new Intl.DateTimeFormat(undefined, { dateStyle: 'full', timeStyle: 'short' })

const RANK = { working: 0, queued: 1, idle: 2 }
const rank = (t: Talk) => RANK[t.state ?? 'idle']
const byActivity = (a: Talk, b: Talk) => rank(a) - rank(b) || Date.parse(b.since) - Date.parse(a.since)

/** What a bot of the caller's is doing in each of its conversations, as it goes. */
export function BotActivity({ bot, agent }: { bot: Workspace; agent: TeamAgent | undefined }) {
  const online = !!agent?.session?.online
  const session = useSession(online && bot.show_session ? bot.id : undefined)
  if (!bot.show_session) {
    return (
      <Notice title="Its activity is turned off">
        Turn it on in{' '}
        <Link to={`/agents/${bot.id}/settings`} className="text-link underline underline-offset-2">
          its settings
        </Link>{' '}
        to see it here.
      </Notice>
    )
  }
  if (!online) return <Notice title="The bot is not running">Its activity shows here while it runs.</Notice>
  if (session.status === 'silent') {
    return (
      <Notice title="The bot did not answer">
        Its image may have an older ahoy program, which does not show what it does. Build the bot again with the latest one.
      </Notice>
    )
  }
  if (session.status !== 'shown') {
    return (
      <p role="status" className="p-5 text-muted-foreground">
        Asking the bot what it is doing…
      </p>
    )
  }
  if (!session.talks?.length) {
    return <Notice title="It has done nothing since it started">When someone writes to it, you see here what it does.</Notice>
  }
  return <Talks talks={session.talks} session={session} />
}

function Notice({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="m-5 rounded-lg border px-4 py-3 text-[13px]">
      <p className="font-medium">{title}</p>
      <p className="text-muted-foreground">{children}</p>
    </div>
  )
}

function Talks({ talks, session }: { talks: Talk[]; session: SessionView }) {
  const [params] = useSearchParams()
  const narrow = useNarrow()
  const sorted = [...talks].sort(byActivity)
  // The one it opened with stays open when the bot goes to another.
  const [first] = useState(sorted[0]?.id)
  const picked = sorted.find((t) => t.id === params.get('talk'))
  const open = picked ?? (narrow ? undefined : (sorted.find((t) => t.id === first) ?? sorted[0]))
  return (
    <div className="flex h-full min-h-0">
      {!(narrow && open) && (
        <nav aria-label="Conversations of the bot" className="w-full shrink-0 overflow-y-auto p-2 md:w-64 md:border-r">
          <ul className="space-y-0.5">
            {sorted.map((t) => (
              <li key={t.id}>
                <Link
                  to={`?talk=${encodeURIComponent(t.id)}`}
                  aria-current={t.id === open?.id || undefined}
                  className={cn('block rounded-md px-2.5 py-2 hover:bg-hover', t.id === open?.id && 'bg-selected')}
                >
                  <span className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate font-medium">{t.title}</span>
                    <TalkState talk={t} />
                  </span>
                  <span className="block truncate text-[13px] text-muted-foreground">{lastSaid(session.entries, t.id)}</span>
                </Link>
              </li>
            ))}
          </ul>
        </nav>
      )}
      {open && <OpenTalk key={open.id} talk={open} session={session} back={narrow} />}
    </div>
  )
}

const lastSaid = (entries: SessionEntry[], talk: string) => entries.filter((e) => e.talk === talk && e.kind === 'said').at(-1)?.text

function TalkState({ talk }: { talk: Talk }) {
  if (talk.state === 'working') {
    return (
      <span className="flex shrink-0 items-center gap-1 text-xs text-muted-foreground">
        <Loader aria-label="Working" className="size-3.5 motion-safe:animate-spin" />
        <Since key={talk.since} from={talk.since} />
      </span>
    )
  }
  return <span className="shrink-0 text-xs text-faint">{talk.state === 'queued' ? 'Waiting' : ago(talk.since)}</span>
}

function OpenTalk({ talk, session, back }: { talk: Talk; session: SessionView; back: boolean }) {
  const entries = session.entries.filter((e) => e.talk === talk.id && !isSent(e))
  const box = useRef<HTMLDivElement>(null)
  const atEnd = useRef(true)
  // It follows what is new, unless one went up to read.
  useLayoutEffect(() => {
    if (box.current && atEnd.current) box.current.scrollTop = box.current.scrollHeight
  }, [session.entries, talk.state])
  const path = talk.room && `/${talk.title.startsWith('#') ? 'rooms' : 'dms'}/${talk.room}${talk.thread ? `?thread=${talk.thread}` : ''}`

  return (
    <section aria-label={talk.title} className="flex min-w-0 flex-1 flex-col">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b px-4">
        {back && (
          <BackLink to="?" aria-label="Back to its conversations" className="-ml-2 grid size-9 place-items-center rounded-md hover:bg-hover">
            <ChevronLeft className="size-5" aria-hidden />
          </BackLink>
        )}
        <h2 className="min-w-0 flex-1 truncate font-medium">{talk.title}</h2>
        {path && (
          <Button asChild variant="outline" size="sm">
            <Link to={path}>Open conversation</Link>
          </Button>
        )}
      </div>
      <div
        ref={box}
        className="min-h-0 flex-1 overflow-y-auto px-4 pb-6"
        onScroll={(e) => {
          const { scrollHeight, scrollTop, clientHeight } = e.currentTarget
          atEnd.current = scrollHeight - scrollTop - clientHeight < 40
        }}
      >
        <p className="flex items-start gap-2 py-3 text-[13px] text-muted-foreground">
          <Lock aria-hidden className="mt-0.5 size-3.5 shrink-0" />
          Only you see this. The bot forgets it when it restarts, and the server does not keep it.
        </p>
        {session.loadEarlier && (
          <Button variant="outline" size="sm" disabled={session.loadingEarlier} onClick={session.loadEarlier}>
            {session.loadingEarlier ? 'Loading…' : 'Load earlier'}
          </Button>
        )}
        <ol aria-label="What it did" className="space-y-2">
          {entries.map((e) => (
            <Item key={e.id} entry={e} />
          ))}
        </ol>
        {talk.state && (
          <p role="status" className="mt-3 flex items-center gap-2 text-[13px] text-muted-foreground">
            {talk.state === 'working' ? (
              <>
                <Loader aria-hidden className="size-3.5 motion-safe:animate-spin" /> Working
              </>
            ) : (
              'Waiting until it finishes with another conversation'
            )}
          </p>
        )}
      </div>
    </section>
  )
}

/** The tool with which it answers: what it said is an entry of its own. */
const isSent = (e: SessionEntry) => e.kind === 'tool' && e.tool === 'mcp__ahoy__reply' && e.state !== 'failed'

function Item({ entry: e }: { entry: SessionEntry }) {
  switch (e.kind) {
    case 'said':
      return <Words who={e.by || 'Someone'} entry={e} />
    case 'reply':
      return <Words who="The bot answered" entry={e} />
    case 'answer':
      return <Words who="The bot wrote, without sending it" entry={e} quiet />
    case 'thought':
      return (
        <Folded icon={<Lightbulb />} title="Thought" about={e.text}>
          <div className="text-[13px] text-muted-foreground">
            <Markdown text={e.text ?? ''} />
          </div>
        </Folded>
      )
    case 'tool':
      return (
        <Folded icon={<Wrench />} title={toolName(e.tool)} about={e.text} end={<ToolState entry={e} />}>
          {(e.input || e.output) && (
            <>
              {e.input && <Raw label="What it was given" text={e.input} />}
              {e.output && <Raw label="What it returned" text={e.output} />}
            </>
          )}
        </Folded>
      )
    case 'end':
      return <End entry={e} />
    default:
      return <Event icon={<Info />}>{e.text}</Event>
  }
}

function Words({ who, entry: e, quiet }: { who: string; entry: SessionEntry; quiet?: boolean }) {
  return (
    <li className={cn('pt-1.5', quiet && 'text-muted-foreground')}>
      <p className="flex items-baseline gap-1.5">
        <span className={cn('truncate', quiet ? 'text-[13px]' : 'font-semibold')}>{who}</span>
        <time dateTime={e.at} title={full.format(new Date(e.at))} className="shrink-0 text-xs text-faint tabular-nums">
          {clock.format(new Date(e.at))}
        </time>
      </p>
      <Markdown text={e.text ?? ''} />
      {e.cut && <p className="text-[13px] text-muted-foreground">It goes on; only the beginning is shown.</p>}
    </li>
  )
}

/** One line that opens, when there is something inside. */
function Folded({ icon, title, about, end, children }: { icon: ReactNode; title: string; about?: string; end?: ReactNode; children?: ReactNode }) {
  const [open, setOpen] = useState(false)
  const line = (
    <>
      <span className="shrink-0 text-faint [&>svg]:size-3.5" aria-hidden>
        {icon}
      </span>
      <span className="min-w-0 flex-1 truncate">
        {title && <span className="font-medium">{title}</span>} <span className="text-muted-foreground">{about}</span>
      </span>
      {end}
    </>
  )
  if (!children) return <li className="flex items-center gap-2 py-0.5 pl-5 text-[13px]">{line}</li>
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex w-full items-center gap-1.5 rounded-md py-0.5 text-left text-[13px] hover:bg-hover"
      >
        <ChevronRight aria-hidden className={cn('size-3.5 shrink-0 text-faint transition-transform', open && 'rotate-90')} />
        {line}
      </button>
      {open && <div className="mt-1 ml-1.5 space-y-2 border-l pl-4">{children}</div>}
    </li>
  )
}

function Raw({ label, text }: { label: string; text: string }) {
  return (
    <div>
      <p className="text-xs text-faint">{label}</p>
      <pre className="max-h-80 overflow-auto rounded-md bg-sunk p-2 font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]">{text}</pre>
    </div>
  )
}

function ToolState({ entry: e }: { entry: SessionEntry }) {
  return (
    <span className="flex shrink-0 items-center gap-1 text-xs text-faint tabular-nums">
      {!!e.ms && e.ms >= 100 && lasted(e.ms)}
      {e.state === 'running' && <Loader aria-label="Running" className="size-3.5 motion-safe:animate-spin" />}
      {e.state === 'done' && <Check aria-label="Done" className="size-3.5" />}
      {e.state === 'failed' && <CircleX aria-label="Failed" className="size-3.5 text-destructive" />}
      {e.state === 'stopped' && <Square aria-label="Stopped" className="size-3" />}
    </span>
  )
}

function End({ entry: e }: { entry: SessionEntry }) {
  const time = e.ms ? ` · ${lasted(e.ms)}` : ''
  if (e.state === 'failed') {
    return (
      <Event icon={<CircleAlert />} tone="text-destructive">
        It failed{e.text ? `: ${e.text}` : ''}
      </Event>
    )
  }
  if (e.state === 'stopped') return <Event icon={<Square />}>It was stopped{time}</Event>
  return <Event icon={<Check />}>Finished{time}</Event>
}

function Event({ icon, tone, children }: { icon: ReactNode; tone?: string; children: ReactNode }) {
  return (
    <li className={cn('flex items-start gap-2 text-[13px] text-muted-foreground [&>svg]:mt-0.5 [&>svg]:size-3.5 [&>svg]:shrink-0', tone)}>
      {icon}
      <p className="min-w-0 [overflow-wrap:anywhere]">{children}</p>
    </li>
  )
}
