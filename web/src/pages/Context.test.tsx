import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { ContextDocument, ContextProposal, ContextSection, ContextVersion, Room } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { choose, json, makeMe, renderApp, writeIn, writtenIn, noPush } from '@/test/utils'

const READ = ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read']
const AT = '2026-01-02T12:00:00Z'

const launch: Room = {
  id: 'r-1',
  kind: 'room',
  slug: 'launch',
  name: 'Launch',
  topic: '',
  visibility: 'private',
  join_policy: 'invite',
  wake_mode: 'mention',
  context_requires_approval: false,
  default: false,
  agents_paused: false,
  role: 'member',
  actions: ['post', 'edit_context', 'add_agents'],
  people: 2,
  agents: 1,
  created_at: AT,
  updated_at: AT,
}

/** The server's side of a context: it keeps every version and refuses an old base. */
class FakeContext {
  readonly versions = new Map<ContextSection, ContextVersion[]>()
  actions: ContextDocument['actions'] = ['edit', 'decide']
  proposals: ContextProposal[] = []

  constructor(...sections: ContextSection[]) {
    for (const s of sections) this.versions.set(s, [])
  }

  write(section: ContextSection, body: string, by = 'Bob', reverted_from?: number): ContextVersion {
    const all = this.versions.get(section)!
    const handle = by.toLowerCase()
    const next: ContextVersion = {
      section,
      version: all.length + 1,
      body,
      author: { kind: 'person', user_id: handle, handle, name: by },
      created_at: AT,
      reverted_from,
    }
    all.push(next)
    return next
  }

  propose(section: ContextSection, body: string): void {
    this.proposals.push({
      id: `p-${this.proposals.length + 1}`,
      section,
      base_version: this.current(section).version,
      body,
      author: { kind: 'agent', user_id: 'bob', workspace_id: 'w-2', handle: 'bob/laptop', name: 'Laptop' },
      created_at: AT,
    })
  }

  private decide(id: string, what: string, base?: number): Response {
    const p = this.proposals.find((p) => p.id === id)!
    if (what === 'approve' && base !== this.current(p.section).version) {
      return json({ error: { code: 'CONFLICT', message: 'it has changed' } }, 409)
    }
    this.proposals = this.proposals.filter((other) => other !== p)
    if (what === 'reject') return new Response(null, { status: 204 })
    const version = this.write(p.section, p.body)
    Object.assign(version, { author: p.author, approved_by: { handle: 'ann', name: 'Ann' } })
    return json(version)
  }

  current(section: ContextSection): ContextVersion {
    return this.versions.get(section)?.at(-1) ?? { section, version: 0, body: '' }
  }

  answer(method: string, rest: string, sent?: { base_version: number; body?: string; version?: number }): Response {
    if (!rest) return json({ sections: [...this.versions.keys()].map((s) => this.current(s)), actions: this.actions })
    const [name = '', what, number] = rest.slice(1).split('/')
    if (name === 'proposals') {
      if (method === 'POST') return this.decide(what!, number!, sent?.base_version)
      return json({ items: this.proposals, page: { total: this.proposals.length, limit: 20, offset: 0 } })
    }
    const section = name as ContextSection
    const all = this.versions.get(section)!
    if (method === 'GET' && number) return json(all[Number(number) - 1])
    if (method === 'GET') {
      const items = [...all].reverse().map((v) => ({ ...v, body: undefined }))
      return json({ items, page: { total: items.length, limit: 20, offset: 0 } })
    }
    if (sent!.base_version !== all.length) return json({ error: { code: 'CONFLICT', message: 'it has changed' } }, 409)
    if (what === 'revert') return json(this.write(section, all[sent!.version! - 1]!.body, 'Ann', sent!.version))
    return json(this.write(section, sent!.body!, 'Ann'))
  }
}

function serve({ room = launch, permissions = [...READ, 'ahoy:context:write'], refuse = false } = {}) {
  const doc = new FakeContext('goal', 'decisions', 'status', 'questions', 'links')
  const sent: { key: string; body: unknown }[] = []
  const server = { doc, sent, refuse }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      const path = url.split('?')[0]!
      const body = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
      if (method !== 'GET') sent.push({ key: `${method} ${path}`, body })
      if (server.refuse && method === 'PUT') return json({ error: { code: 'INTERNAL', message: 'out of order' } }, 500)
      if (path.startsWith('/api/v1/rooms/r-1/context')) return doc.answer(method, path.slice(25), body)
      if (path === '/api/v1/context/proposals') {
        const items = doc.proposals.map((p) => ({ ...p, room: { id: 'r-1', slug: 'launch', name: 'Launch' } }))
        return json({ items, page: { total: items.length, limit: 50, offset: 0 } })
      }
      if (path === '/api/v1/me') return json(makeMe({ permissions }))
      if (path === '/api/v1/push') return noPush()
      if (path === '/api/v1/rooms/r-1') return json(room)
      if (url.startsWith('/api/v1/rooms?joined=true')) {
        return json({ items: [room], page: { total: 1, limit: 200, offset: 0 } })
      }
      if (path.startsWith('/api/v1/rooms/r-1/messages')) {
        return json({ items: [], page: { more: false, rev: 0, seq: 0 } })
      }
      if (path === '/api/v1/unread') return json({ items: [] })
      if (path === '/api/v1/people/me') return json({ error: { code: 'NOT_FOUND', message: 'person not found' } }, 404)
      return json({ items: [], page: { total: 0, limit: 50, offset: 0 } })
    }),
  )
  return server
}

const section = (name: string) => screen.findByRole('region', { name })
const goal = () => section('Goal')
const waiting = () => section('Waiting for approval')
const press = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }))
const editor = () => screen.findByRole('textbox', { name: 'Goal' })
const linesOf = (list: HTMLElement) => within(list).getAllByRole('listitem').map((li) => li.textContent)

/** Someone else writes, and the server says so. */
const theyWrite = (doc: FakeContext, body: string) =>
  act(() => {
    doc.write('goal', body)
    FakeEventSource.last.say('context')
  })

describe('context of a room', () => {
  it('writes a section for the first time', async () => {
    const { doc, sent } = serve()
    renderApp('/rooms/r-1/context')
    expect(await goal()).toHaveTextContent('Nobody has written this yet.')
    expect(screen.queryByRole('button', { name: 'History of Goal' })).not.toBeInTheDocument()

    await press('Edit Goal')
    await writeIn(await editor(), 'Ship it: https://acme.test/plan.')
    await press('Save')
    expect(await within(await goal()).findByRole('link')).toHaveAttribute('href', 'https://acme.test/plan')
    expect(await goal()).toHaveTextContent('Ann')
    expect(screen.queryByRole('textbox', { name: 'Goal' })).not.toBeInTheDocument()
    expect(sent).toEqual([
      { key: 'PUT /api/v1/rooms/r-1/context/goal', body: { base_version: 0, body: 'Ship it: https://acme.test/plan.' } },
    ])
    expect(doc.current('goal').version).toBe(1)
  })

  it('shows what others write as it happens', async () => {
    const { doc } = serve()
    renderApp('/rooms/r-1/context')
    await goal()
    await theyWrite(doc, 'Ship on Friday')
    await waitFor(async () => expect(await goal()).toHaveTextContent('Ship on Friday'))
  })

  it('never loses a draft when the section changes, and lets its writer decide', async () => {
    const { doc, sent } = serve()
    doc.write('goal', 'one\ntwo')
    renderApp('/rooms/r-1/context')
    await press('Edit Goal')
    await writeIn(await editor(), '\nmine')
    await theyWrite(doc, 'one\ntheirs')

    expect(await screen.findByText('Bob changed this section while you were writing.')).toBeInTheDocument()
    expect(writtenIn(await editor())).toBe('one\ntwo\nmine')
    expect(linesOf(screen.getByRole('list', { name: 'Your changes over theirs' }))).toEqual([
      'one',
      '−theirs',
      '+two',
      '+mine',
    ])
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    await press('Save mine over it')
    await waitFor(() => expect(doc.current('goal')).toMatchObject({ version: 3, body: 'one\ntwo\nmine' }))
    expect(sent).toHaveLength(1)
  })

  it('discovers the conflict on saving when the notice was lost', async () => {
    const { doc } = serve()
    doc.write('goal', 'one')
    renderApp('/rooms/r-1/context')
    await press('Edit Goal')
    await writeIn(await editor(), ' mine')
    doc.write('goal', 'theirs')
    await press('Save')

    expect(await screen.findByText('Bob changed this section while you were writing.')).toBeInTheDocument()
    expect(writtenIn(await editor())).toBe('one mine')
    expect(doc.current('goal').body).toBe('theirs')
    await press('Discard')
    await press('Discard')
    expect(await goal()).toHaveTextContent('theirs')
    expect(screen.queryByRole('textbox', { name: 'Goal' })).not.toBeInTheDocument()
  })

  it('keeps a draft when saving fails and when leaving the page', async () => {
    const server = serve({ refuse: true })
    renderApp('/rooms/r-1/context')
    await press('Edit Goal')
    await writeIn(await editor(), 'precious')
    await press('Save')
    expect(await screen.findByText('out of order')).toBeInTheDocument()

    const gear = screen.getAllByRole('link', { name: 'Settings' }).find((a) => a.getAttribute('href') === '/me')!
    await userEvent.click(gear)
    await screen.findByRole('heading', { name: 'Me' })
    server.refuse = false
    await userEvent.click(await screen.findByRole('link', { name: /launch/i }))
    await userEvent.click(await screen.findByRole('link', { name: 'Context' }))
    expect(writtenIn(await editor())).toBe('precious')
    await press('Save')
    await waitFor(() => expect(server.doc.current('goal').body).toBe('precious'))
  })

  it('compares versions and brings one back', async () => {
    const { doc, sent } = serve()
    doc.write('goal', 'one\ntwo')
    doc.write('goal', 'one\n2')
    doc.write('goal', 'one\nthree')
    renderApp('/rooms/r-1/context')
    await press('History of Goal')
    const versions = await screen.findByRole('list', { name: 'Versions of Goal' })
    await within(versions).findByText('Version 3')
    expect(screen.queryByRole('button', { name: 'Bring back version 3' })).not.toBeInTheDocument()

    await press('Compare version 2')
    expect(linesOf(await screen.findByRole('list', { name: 'What version 2 changed' }))).toEqual(['one', '−two', '+2'])
    const choice = screen.getByRole('combobox', { name: 'Compare version 2 with' })
    await choose(choice, 'What has changed since')
    expect(linesOf(await screen.findByRole('list', { name: 'What has changed since version 2' }))).toEqual([
      'one',
      '−2',
      '+three',
    ])

    await press('Bring back version 1')
    expect(await screen.findByText('Brought back version 1')).toBeInTheDocument()
    expect(sent).toEqual([{ key: 'POST /api/v1/rooms/r-1/context/goal/revert', body: { base_version: 3, version: 1 } }])
    expect(doc.current('goal').body).toBe('one\ntwo')
  })

  it.each([
    ['the server does not allow it', { actions: [], permissions: [...READ, 'ahoy:context:write'] }],
    ['the team permission is missing', { actions: ['edit' as const, 'decide' as const], permissions: READ }],
  ])('only reads when %s', async (_, { actions, permissions }) => {
    const { doc } = serve({ permissions })
    doc.actions = actions
    doc.write('goal', 'one')
    doc.write('goal', 'two')
    doc.propose('goal', 'three')
    renderApp('/rooms/r-1/context')
    expect(within(await waiting()).getByText('Laptop')).toBeInTheDocument()
    await press('History of Goal')
    await screen.findByRole('button', { name: 'Compare version 1' })
    expect(screen.queryByRole('button', { name: /^(Edit|Bring back|Approve|Reject)/ })).not.toBeInTheDocument()
  })
})

describe('what agents propose', () => {
  it('is counted from the room, shown against the section, and approved', async () => {
    const { doc, sent } = serve()
    doc.write('goal', 'one\ntwo')
    doc.propose('goal', 'one\nthree')
    renderApp('/rooms/r-1')
    await userEvent.click(await screen.findByRole('link', { name: 'Context 1 to approve' }))
    expect(within(await waiting()).getByText('Laptop')).toBeInTheDocument()
    expect(linesOf(screen.getByRole('list', { name: 'What it changes in Goal' }))).toEqual(['one', '−two', '+three'])
    expect(await goal()).toHaveTextContent('two')

    await press('Approve Goal')
    await waitFor(async () => expect(await goal()).toHaveTextContent('Approved by Ann'))
    expect(await goal()).toHaveTextContent('three')
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Waiting for approval' })).not.toBeInTheDocument())
    expect(sent).toEqual([{ key: 'POST /api/v1/rooms/r-1/context/proposals/p-1/approve', body: { base_version: 1 } }])
  })

  it('is compared again when the section moved on before approving', async () => {
    const { doc } = serve()
    doc.propose('goal', 'mine')
    renderApp('/rooms/r-1/context')
    await waiting()
    doc.write('goal', 'theirs')
    await press('Approve Goal')
    expect(await screen.findByText('it has changed')).toBeInTheDocument()
    expect(await screen.findByText(/The section has changed since this was written/)).toBeInTheDocument()
    expect(linesOf(screen.getByRole('list', { name: 'What it changes in Goal' }))).toEqual(['−theirs', '+mine'])
    expect(doc.current('goal').body).toBe('theirs')
    await press('Approve Goal')
    await waitFor(() => expect(doc.current('goal')).toMatchObject({ version: 2, body: 'mine' }))
  })

  it('is thrown away only after asking', async () => {
    const { doc, sent } = serve()
    doc.propose('goal', 'mine')
    renderApp('/rooms/r-1/context')
    await press('Reject')
    expect(sent).toHaveLength(0)
    await press('Reject')
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Waiting for approval' })).not.toBeInTheDocument())
    expect(sent).toEqual([{ key: 'POST /api/v1/rooms/r-1/context/proposals/p-1/reject', body: undefined }])
    expect(doc.current('goal').version).toBe(0)
  })
})

describe('what agents propose, waiting for you', () => {
  it('is shown with the rooms of everything that waits, and approved there', async () => {
    const { doc, sent } = serve()
    doc.write('goal', 'one\ntwo')
    doc.propose('goal', 'one\nthree')
    renderApp('/team')
    await userEvent.click(await screen.findByRole('link', { name: 'Waiting for you 1' }))
    const card = await screen.findByRole('article', { name: 'Goal in #launch' })
    expect(card).toHaveTextContent('Laptop wants to change Goal')
    expect(within(card).getByRole('link', { name: '#launch · Context' })).toHaveAttribute('href', '/rooms/r-1/context')
    await waitFor(() =>
      expect(linesOf(within(card).getByRole('list', { name: 'What it changes in Goal' }))).toEqual(['one', '−two', '+three']),
    )

    await userEvent.click(within(card).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('You approved what Laptop proposed for Goal in #launch.')).toBeInTheDocument()
    expect(await screen.findByText('Nothing is waiting for your decision.')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Waiting for you/ })).not.toBeInTheDocument()
    expect(sent).toEqual([{ key: 'POST /api/v1/rooms/r-1/context/proposals/p-1/approve', body: { base_version: 1 } }])
  })

  it('cannot be decided without the permission to write', async () => {
    const { doc } = serve({ permissions: READ })
    doc.propose('goal', 'mine')
    renderApp('/waiting')
    await screen.findByRole('article', { name: 'Goal in #launch' })
    expect(screen.queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument()
  })
})

describe('context of an agent', () => {
  const open = (answer: Response) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/v1/me') return json(makeMe())
        if (url === '/api/v1/workspaces/w-2/context') return answer.clone()
        return json({ items: [], page: { total: 0, limit: 50, offset: 0 } })
      }),
    )
    renderApp('/workspaces/w-2/context')
  }

  it('shows only the sections the server gives', async () => {
    open(
      json({
        agent: { handle: 'bob/laptop', name: 'Laptop' },
        sections: [{ section: 'public', version: 1, body: 'Ask me about deploys', created_at: AT }],
        actions: [],
      }),
    )
    expect(await screen.findByRole('heading', { name: 'Context of Laptop' })).toBeInTheDocument()
    expect(await section('Public')).toHaveTextContent('Ask me about deploys')
    expect(screen.queryByRole('region', { name: 'Private' })).not.toBeInTheDocument()
  })

  it('explains one the caller has not met', async () => {
    open(json({ error: { code: 'NOT_FOUND', message: 'workspace not found' } }, 404))
    expect(await screen.findByRole('alert')).toHaveTextContent('you don’t share a channel with it')
  })
})
