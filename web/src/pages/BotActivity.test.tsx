import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Workspace } from '@/lib/api'
import type { SessionEntry } from '@/lib/session'
import { FakeEventSource } from '@/test/eventSource'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const then = '2026-01-02T12:00:00Z'
const bot = {
  id: 'w-1',
  owner_id: 'u-1',
  handle: 'helper',
  name: 'Helper',
  description: '',
  visibility: 'team',
  wake_policy: 'anyone',
  paused: false,
  show_session: true,
  bot: true,
  review_answers: false,
  files: 'free',
  created_at: then,
  updated_at: then,
} satisfies Workspace

function serve(over: Partial<Workspace> = {}, online = true) {
  const w = { ...bot, ...over }
  const agent = { ...w, needs_approval: false, mine: true, session: { online, state: 'working', last_seen_at: then, via: 'key', tool: 'rness' } }
  mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:team:read'] })),
    'GET /api/v1/workspaces/w-1': json(w),
    'GET /api/v1/team/agents?limit=200&offset=0': json({ items: [agent], page: { total: 1, limit: 200, offset: 0 } }),
  })
}

const looks = () => FakeEventSource.opened.filter((s) => s.url.startsWith('/api/v1/workspaces/w-1/session'))
const entry = (id: string, over: Partial<SessionEntry>): SessionEntry => ({ id, kind: 'answer', at: then, talk: 'a', ...over })

async function send(update: object) {
  await waitFor(() => expect(looks()).not.toHaveLength(0))
  act(() => looks().at(-1)!.say('session', { view: 'v', status: 'shown', doing: { what: '' }, ...update }))
}

describe('the activity of a bot', () => {
  it('shows each conversation, with what it thinks and its tools folded', async () => {
    serve()
    renderApp('/agents/w-1/activity')
    expect(await screen.findByText('Asking the bot what it is doing…')).toBeInTheDocument()
    await send({
      reset: true,
      talks: [
        { id: 'b', title: 'Bob', room: 'r-2', since: then },
        { id: 'a', title: '#sales', room: 'r-1', thread: 'm-1', state: 'working', since: then },
      ],
      entries: [
        entry('1', { kind: 'said', by: 'Ann', text: 'How much did we sell?' }),
        entry('2', { kind: 'thought', text: 'I need the report' }),
        entry('3', { kind: 'tool', text: 'cat report', state: 'running', input: 'cat report.csv' }),
        entry('4', { kind: 'said', by: 'Bob', text: 'Hi there', talk: 'b' }),
      ],
    })
    const talk = await screen.findByRole('region', { name: '#sales' }) // the one it works on
    expect(within(talk).getByText('How much did we sell?')).toBeInTheDocument()
    expect(within(talk).getByRole('link', { name: 'Open conversation' })).toHaveAttribute('href', expect.stringMatching(/\/rooms\/r-1\?thread=m-1$/))
    expect(within(talk).queryByText('Hi there')).not.toBeInTheDocument()
    expect(within(talk).queryByText('What it was given')).not.toBeInTheDocument()

    await send({
      entries: [
        entry('3', { kind: 'tool', text: 'cat report', state: 'done', input: 'cat report.csv', output: '42 boats' }),
        entry('5', { kind: 'tool', tool: 'mcp__ahoy__reply', state: 'done' }),
        entry('6', { kind: 'reply', text: 'We sold 42' }),
        entry('7', { kind: 'end', state: 'done', ms: 65_000 }),
      ],
      talks: [{ id: 'a', title: '#sales', room: 'r-1', thread: 'm-1', since: '2026-01-02T12:01:00Z' }],
    })
    await userEvent.click(within(talk).getByRole('button', { name: /cat report/ }))
    expect(within(talk).getByText('42 boats')).toBeInTheDocument()
    expect(within(talk).getByText('We sold 42')).toBeInTheDocument()
    expect(within(talk).queryByText('ahoy · reply')).not.toBeInTheDocument()
    expect(within(talk).getByText('Finished · 1 min')).toBeInTheDocument()

    await send({ talks: [{ id: 'b', title: 'Bob', room: 'r-2', state: 'working', since: '2026-01-02T12:02:00Z' }] })
    expect(screen.getByRole('region', { name: '#sales' })).toBeInTheDocument() // one goes on reading
    await userEvent.click(screen.getByRole('link', { name: /Bob/ }))
    expect(within(screen.getByRole('region', { name: 'Bob' })).getByText('Hi there')).toBeInTheDocument()
  })

  it('keeps apart what each environment sends', async () => {
    serve()
    renderApp('/agents/w-1/activity')
    const said = (text: string, talk: string) => [entry('1', { kind: 'said', by: 'Ann', text, talk })]
    await send({ reset: true, place: 1, talks: [{ id: 'a', title: '#one', since: then }], entries: said('first', 'a') })
    await send({ reset: true, place: 2, talks: [{ id: 'b', title: '#two', since: then }], entries: said('second', 'b') })
    const list = await screen.findByRole('navigation', { name: 'Conversations of the bot' })
    expect(within(list).getByRole('link', { name: /#one/ })).toHaveTextContent('first')
    expect(within(list).getByRole('link', { name: /#two/ })).toHaveTextContent('second')
    await send({ reset: true, place: 1 }) // it restarted
    expect(within(list).queryByRole('link', { name: /#one/ })).not.toBeInTheDocument()
    expect(within(list).getByRole('link', { name: /#two/ })).toBeInTheDocument()
  })

  it('says why there is nothing to see', async () => {
    serve({}, false)
    const { unmount } = renderApp('/agents/w-1/activity')
    expect(await screen.findByText('The bot is not running')).toBeInTheDocument()
    unmount()
    serve({ show_session: false })
    renderApp('/agents/w-1/activity')
    expect(await screen.findByText('Its activity is turned off')).toBeInTheDocument()
    expect(looks()).toHaveLength(0)
  })
})
