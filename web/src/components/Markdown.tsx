import type { Nodes, Parents, RootContent, Table, Text } from 'mdast'
import { toString } from 'mdast-util-to-string'
import { Fragment, lazy, memo, Suspense, useMemo, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import type { Mention } from '@/lib/api'
import { useCopy } from '@/lib/copy'
import { addressOf, misleads, parse, siteOf } from '@/lib/markdown'
import { piecesOf } from '@/lib/mentions'
import { cn } from '@/lib/utils'

// The colours of the code are not worth waiting for, nor failing for.
const Highlighted = lazy(() => import('@/components/Highlighted').catch(() => ({ default: Plain })))

const LONGEST = 6_000 // characters of code: colouring some languages takes the square of them
const NOBODY: Mention[] = []

interface Context {
  source: string
  mentions: Mention[]
  me?: string
  /** Already in a link, where there cannot be another. */
  linked?: boolean
}

/**
 * What people and agents write, which is Markdown. Its HTML is text like any
 * other, and no image of it is loaded: that would ask another site for it.
 */
export const Markdown = memo(function Markdown({
  text,
  mentions = NOBODY,
  me,
  after,
  className,
}: {
  text: string
  /** Who it calls, as the server found them. */
  mentions?: Mention[]
  /** The caller, whose mentions stand out. */
  me?: string
  /** Goes at the end of its last line. */
  after?: ReactNode
  className?: string
}) {
  const parsed = useMemo(() => parse(text), [text])
  const all = cn('space-y-2 leading-[21px] break-words', className)
  if (!parsed) {
    return (
      <div className={all}>
        <p className="whitespace-pre-wrap">
          {called(text, { source: text, mentions, me })}
          {after}
        </p>
      </div>
    )
  }
  const context = { source: parsed.source, mentions, me }
  const blocks = parsed.root.children
  const inLine = blocks.at(-1)?.type === 'paragraph'
  return (
    <div className={all}>
      {blocks.map((node, i) => (
        <Block
          key={i}
          node={node}
          context={context}
          top
          after={inLine && i === blocks.length - 1 ? after : undefined}
        />
      ))}
      {!inLine && after && <p>{after}</p>}
    </div>
  )
})

function Block({
  node,
  context,
  top,
  after,
}: {
  node: RootContent
  context: Context
  top?: boolean
  after?: ReactNode
}) {
  const blocks = (parent: Parents) =>
    parent.children.map((child, i) => <Block key={i} node={child as RootContent} context={context} />)
  switch (node.type) {
    case 'paragraph':
      return (
        <p className="whitespace-pre-wrap">
          {top && indentOf(node, context.source)}
          {inline(node, context, top)}
          {after}
        </p>
      )
    case 'heading':
      return (
        <p
          role="heading"
          aria-level={Math.min(node.depth + 2, 6)}
          className={cn(
            'font-semibold not-first:pt-1',
            node.depth === 1 && 'text-[17px] leading-6',
            node.depth === 2 && 'text-[15px]',
          )}
        >
          {inline(node, context)}
        </p>
      )
    case 'blockquote':
      return <blockquote className="space-y-2 border-l-[3px] pl-3 text-muted-foreground">{blocks(node)}</blockquote>
    case 'list': {
      const items = node.children.map((item, i) => (
        <li key={i} className={cn('space-y-1', typeof item.checked === 'boolean' && 'relative list-none')}>
          {typeof item.checked === 'boolean' && (
            <input
              type="checkbox"
              checked={item.checked}
              disabled
              aria-label={item.checked ? 'Done' : 'To do'}
              className="absolute top-1 -left-5 size-3.5 accent-primary"
            />
          )}
          {blocks(item)}
        </li>
      ))
      if (!node.ordered) return <ul className="list-disc space-y-0.5 pl-6 [&_ul]:list-[circle]">{items}</ul>
      const start = node.start ?? 1
      // The numbers go outside of the text, and long ones need the room.
      const digits = String(start + items.length - 1).length
      return (
        <ol
          start={start}
          className="list-decimal space-y-0.5 pl-6"
          style={digits > 2 ? { paddingLeft: `${digits + 2}ch` } : undefined}
        >
          {items}
        </ol>
      )
    }
    case 'code':
      return <CodeBlock code={node.value} language={node.lang ?? ''} />
    case 'thematicBreak':
      return <hr className="my-3" />
    case 'table':
      return <Grid table={node} context={context} />
    default:
      return (
        <p className="whitespace-pre-wrap">{inline({ type: 'paragraph', children: [node] } as Parents, context)}</p>
      )
  }
}

function inline(parent: Parents, context: Context, top?: boolean): ReactNode[] {
  return parent.children.map((node, i) => <Fragment key={i}>{piece(node, context, top)}</Fragment>)
}

function piece(node: Nodes, context: Context, top?: boolean): ReactNode {
  switch (node.type) {
    case 'text':
      return called(top ? asWritten(node, context.source) : node.value, context)
    case 'strong':
      return <strong className="font-semibold">{inline(node, context, top)}</strong>
    case 'emphasis':
      return <em>{inline(node, context, top)}</em>
    case 'delete':
      return <del>{inline(node, context, top)}</del>
    case 'inlineCode':
      return (
        <code className="rounded bg-foreground/6 px-1 py-0.5 font-mono text-[0.88em]">
          {called(node.value, context)}
        </code>
      )
    case 'break':
      return <br />
    case 'link':
      return (
        <Address url={node.url} label={toString(node)}>
          {inline(node, { ...context, mentions: NOBODY, linked: true })}
        </Address>
      )
    case 'image':
      if (context.linked) return node.alt || 'image'
      return (
        <Address url={node.url} label={node.alt ?? ''}>
          {node.alt || 'image'}
        </Address>
      )
    default:
      return 'value' in node ? node.value : toString(node)
  }
}

/** A link, which never hides where it goes. */
function Address({ url, label, children }: { url: string; label: string; children: ReactNode }) {
  const href = addressOf(url)
  const elsewhere = href ? misleads(label, href) : label !== url
  return (
    <>
      {href ? (
        <a
          href={href}
          title={href}
          target="_blank"
          rel="noreferrer"
          className="text-link underline underline-offset-2 [unicode-bidi:isolate]"
        >
          {children}
        </a>
      ) : (
        children
      )}
      {elsewhere && (
        <span className="text-muted-foreground [unicode-bidi:isolate]"> ({href ? siteOf(href) || url : url})</span>
      )}
    </>
  )
}

/** A text with those it calls. */
function called(text: string, { mentions, me }: Context): ReactNode {
  if (mentions.length === 0) return text
  return piecesOf(text, mentions).map(({ text, mention }, i) => {
    if (!mention) return text
    const mine = mention.user_id === me && !mention.workspace_id
    return (
      <span key={i} className={cn('rounded-[3px] px-0.5 text-link', mine && 'bg-link-soft font-medium')}>
        {text}
      </span>
    )
  })
}

/** Markdown drops what a line is indented with, and what was pasted loses its shape. */
function asWritten({ value, position }: Text, source: string): string {
  if (!value.includes('\n') || position?.start.offset === undefined) return value
  const written = source.slice(position.start.offset, position.end.offset).split('\n')
  const lines = value.split('\n')
  if (written.length !== lines.length) return value
  return lines.map((line, i) => (i === 0 ? line : /^[ \t]*/.exec(written[i]!)![0] + line.trimStart())).join('\n')
}

function indentOf({ position }: Nodes, source: string): string {
  const start = position?.start.offset ?? 0
  const line = source.slice(source.lastIndexOf('\n', start - 1) + 1, start)
  return line.trim() ? '' : line
}

function Grid({ table, context }: { table: Table; context: Context }) {
  const [head, ...rows] = table.children
  const cells = (row: typeof head, Cell: 'th' | 'td') =>
    row?.children.map((cell, i) => (
      <Cell key={i} style={{ textAlign: table.align?.[i] ?? undefined }}>
        {inline(cell, context)}
      </Cell>
    ))
  return (
    <div className="w-fit max-w-full overflow-x-auto rounded-md border">
      <table className="text-left text-[13px] [&_td]:border-t [&_td]:px-3 [&_td]:py-1.5 [&_td]:align-top [&_th]:bg-foreground/4 [&_th]:px-3 [&_th]:py-1.5 [&_th]:font-medium [&_:is(td,th)]:max-w-80 [&_:is(td,th)]:min-w-16">
        <thead>
          <tr>{cells(head, 'th')}</tr>
        </thead>
        <tbody>
          {rows.map((row, i) => (
            <tr key={i}>{cells(row, 'td')}</tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Plain({ code }: { code: string; language: string }) {
  return code
}

function CodeBlock({ code, language }: { code: string; language: string }) {
  const { copied, copy } = useCopy()
  return (
    <div className="group/code relative rounded-md border bg-foreground/4">
      <Button
        variant="outline"
        size="sm"
        className="absolute top-1.5 right-1.5 opacity-0 group-hover/code:opacity-100 focus-visible:opacity-100 pointer-coarse:static pointer-coarse:ml-auto pointer-coarse:flex pointer-coarse:border-0 pointer-coarse:bg-transparent pointer-coarse:text-muted-foreground pointer-coarse:opacity-100"
        aria-label="Copy code"
        onClick={() => copy(code)}
      >
        {copied === undefined ? 'Copy' : copied ? 'Copied' : 'Not copied'}
      </Button>
      <pre className="overflow-x-auto px-3 py-2.5 font-mono text-[13px] leading-5 pointer-coarse:pt-0">
        <code>
          {language && code.length <= LONGEST ? (
            <Suspense fallback={code}>
              <Highlighted code={code} language={language} />
            </Suspense>
          ) : (
            code
          )}
        </code>
      </pre>
      <span role="status" className="sr-only">
        {copied === undefined ? '' : copied ? 'Code copied' : 'The browser did not allow copying it'}
      </span>
    </div>
  )
}
