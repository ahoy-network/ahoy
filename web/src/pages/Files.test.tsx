import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Draft, FilePolicy, Room } from '@/lib/api'
import { Attachments, sizeText, stricter } from '@/lib/files'
import { FakeRoom } from '@/test/room'
import { choose, json, makeMe, renderApp } from '@/test/utils'

const PERMISSIONS = ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:message:send', 'ahoy:admin:access']
const POLICY: FilePolicy = { people: true, agents: 'ask', max_bytes: 25 * 2 ** 20, space_bytes: 10 * 2 ** 30 }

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
  actions: ['post'],
  people: 1,
  agents: 1,
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const wanted: Draft = {
  id: 'd-1',
  origin: 'file',
  state: 'ready',
  body: 'the plan you asked for',
  files: [{ id: 'f-9', name: 'plan.pdf', size: 2048 }],
  agent: { workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' },
  room: { id: 'r-2', kind: 'dm', slug: '', name: '', between: 'mixed' },
  to: [{ kind: 'person', user_id: 'u-2', handle: 'bob', name: 'Bob' }],
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const desk = {
  id: 'w-1',
  owner_id: 'u-1',
  handle: 'desk',
  name: 'Desk',
  description: '',
  visibility: 'team',
  wake_policy: 'anyone',
  paused: false,
  show_session: true,
  review_answers: false,
  files: 'free',
}

/** A server that takes files four bytes at a time. */
function serve({ policy = POLICY, drafts = [] as Draft[] } = {}) {
  const talk = new FakeRoom()
  const kept = { policy, drafts, uploads: [] as { id: string; name: string; size: number; text: string }[], calls: [] as string[], fail: 0 }
  const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })
  vi.stubGlobal('fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const key = `${method} ${path}`
    const body = typeof init?.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : undefined
    if (method !== 'GET') kept.calls.push(body ? `${key} ${JSON.stringify(body)}` : key)
    const url = new URL(path, 'http://ahoy.test')
    const upload = kept.uploads.find((u) => url.pathname === `/api/v1/files/${u.id}/content`)
    if (key === 'POST /api/v1/files') {
      const { name, size } = body as { name: string; size: number }
      if (size > kept.policy.max_bytes) return json({ error: { code: 'VALIDATION', message: 'files can have at most 25 MB here' } }, 400)
      const id = `f-${kept.uploads.length + 1}`
      kept.uploads.push({ id, name, size, text: '' })
      return json({ id, received: 0, ready: size === 0, part_bytes: 4 }, 201)
    }
    if (method === 'PUT' && upload) {
      if (kept.fail > 0) {
        kept.fail--
        throw new TypeError('Failed to fetch')
      }
      upload.text = upload.text.slice(0, Number(url.searchParams.get('offset'))) + (await text(init!.body as Blob))
      return json({ id: upload.id, received: upload.text.length, ready: upload.text.length === upload.size, part_bytes: 4 })
    }
    if (key === 'PUT /api/v1/files/policy') return json((kept.policy = body as unknown as FilePolicy))
    if (key === 'PATCH /api/v1/workspaces/w-1') return json({ ...desk, ...body })
    if (key === 'POST /api/v1/drafts/d-1/send' || method === 'DELETE') {
      kept.drafts = []
      return method === 'DELETE' ? new Response(null, { status: 204 }) : json({ room_id: 'r-2', message_id: 'msg-9' })
    }
    if (key === 'GET /api/v1/bots/runner') return json({ state: 'none' })
    if (key === 'GET /api/v1/bots/runs') return json([])
    if (url.pathname.startsWith('/api/v1/rooms/r-1/messages')) return talk.answer(method, path, body)!
    const routes: Record<string, () => Response> = {
      '/api/v1/me': () => json(makeMe({ permissions: PERMISSIONS })),
      '/api/v1/files/policy': () => json(kept.policy),
      '/api/v1/files/space': () => json({ used_bytes: 3 * 2 ** 30 }),
      '/api/v1/rooms/r-1': () => json(launch),
      '/api/v1/workspaces/w-1': () => json(desk),
      '/api/v1/drafts': () => list(...kept.drafts),
      '/api/v1/unread': () => json({ items: [] }),
      '/api/v1/exchanges': () => json({ items: [] }),
    }
    if (url.pathname.endsWith('/context')) return json({ error: { code: 'NOT_FOUND', message: 'none' } }, 404)
    return routes[url.pathname]?.() ?? list()
  })
  return { talk, kept }
}

const text = (b: Blob) =>
  new Promise<string>((done) => {
    const reader = new FileReader()
    reader.onload = () => done(reader.result as string)
    reader.readAsText(b)
  })

const box = () => screen.findByRole('textbox', { name: 'Message #launch' })
const send = () => screen.getByRole('button', { name: 'Send' })

describe('files in messages', () => {
  it('uploads in parts, and sends them with the message or alone', async () => {
    const { talk, kept } = serve()
    renderApp('/rooms/r-1')
    await box()
    await screen.findByRole('button', { name: 'Attach files' })
    await userEvent.upload(screen.getByLabelText('Files'), new File(['0123456789'], 'notes.txt'))
    const chosen = screen.getByRole('list', { name: 'Files to send' })
    expect(await within(chosen).findByText('10 B')).toBeInTheDocument()
    expect(kept.uploads).toEqual([{ id: 'f-1', name: 'notes.txt', size: 10, text: '0123456789' }])

    await userEvent.click(send())
    await waitFor(() => expect(talk.messages[0]).toMatchObject({ body: '', files: [{ id: 'f-1' }] }))
    expect(screen.queryByRole('list', { name: 'Files to send' })).not.toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'Download f-1.txt, 1 B' })).toHaveAttribute('href', '/api/v1/files/f-1/content')
  })

  it('says why one is refused, does not send without it, and forgets one taken away', async () => {
    const { kept } = serve({ policy: { ...POLICY, max_bytes: 5 } })
    renderApp('/rooms/r-1')
    await userEvent.type(await box(), 'look')
    await userEvent.upload(await screen.findByLabelText('Files'), [new File(['ok'], 'a.txt'), new File(['too long'], 'b.txt')])
    expect(await screen.findByRole('alert')).toHaveTextContent('files can have at most 25 MB here')
    expect(send()).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Remove b.txt' }))
    expect(send()).toBeEnabled()
    await userEvent.click(screen.getByRole('button', { name: 'Remove a.txt' }))
    expect(kept.calls.at(-1)).toBe('DELETE /api/v1/files/f-1')
  })

  it('goes on from the last part when the connection fails', async () => {
    const { kept } = serve()
    kept.fail = 1
    const files = new Attachments()
    files.add([new File(['0123456789'], 'a.txt')])
    await waitFor(() => expect(files.snapshot()[0]?.ready).toBe(true), { timeout: 3000 })
    expect(kept.uploads).toMatchObject([{ text: '0123456789' }])
  })

  it('draws images and offers the rest to save, and nothing when people may not send files', async () => {
    const { talk } = serve({ policy: { ...POLICY, people: false } })
    talk.say('see', {
      files: [
        { id: 'f-1', name: 'shot.png', size: 9, type: 'image/png', width: 640, height: 480 },
        { id: 'f-2', name: 'page.html', size: 9 },
      ],
    })
    renderApp('/rooms/r-1')
    expect(await screen.findByRole('img', { name: 'shot.png' })).toHaveAttribute('src', '/api/v1/files/f-1/content')
    expect(screen.getByRole('link', { name: /Download page.html/ })).toHaveAttribute('download', 'page.html')
    expect(screen.queryByRole('button', { name: 'Attach files' })).not.toBeInTheDocument()
  })
})

describe('files an agent wants to send', () => {
  it('waits for its owner, who sees the file and who gets it', async () => {
    const { kept } = serve({ drafts: [wanted] })
    renderApp('/waiting')
    const card = await screen.findByRole('article', { name: 'Files of Desk' })
    expect(card).toHaveTextContent('Desk wants to send a file to Bob')
    expect(card).toHaveTextContent('You approve only this file.')
    expect(within(card).getByRole('link', { name: 'Download plan.pdf, 2 KB' })).toHaveAttribute('href', '/api/v1/drafts/d-1/files/f-9')
    await userEvent.click(within(card).getByRole('button', { name: 'Send' }))
    expect(await screen.findByText('You sent what Desk wanted for Bob.')).toBeInTheDocument()
    expect(kept.calls).toContain('POST /api/v1/drafts/d-1/send {"body":"the plan you asked for"}')
  })

  it('can only be discarded once the server allows none', async () => {
    serve({ drafts: [wanted], policy: { ...POLICY, agents: 'none' } })
    renderApp('/waiting')
    const card = await screen.findByRole('article', { name: 'Files of Desk' })
    expect(await within(card).findByText('Agents cannot send files in this server.')).toBeInTheDocument()
    expect(within(card).queryByRole('button', { name: 'Send' })).not.toBeInTheDocument()
    expect(within(card).getByRole('button', { name: 'Don’t send' })).toBeInTheDocument()
  })
})

describe('the rule about files', () => {
  it('is set by an administrator', async () => {
    const { kept } = serve()
    renderApp('/admin')
    const rules = await screen.findByRole('list', { name: 'Files' })
    expect(await within(rules).findByText(/3 GB of 10 GB in use/)).toBeInTheDocument()
    await choose(within(rules).getByRole('combobox', { name: 'Agents can send files' }), 'No')
    await waitFor(() => expect(kept.policy).toEqual({ ...POLICY, agents: 'none' }))
    const space = within(rules).getByRole('spinbutton', { name: 'Space in GB' })
    await userEvent.clear(space)
    await userEvent.type(space, '50')
    await userEvent.click(within(rules).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(kept.policy.space_bytes).toBe(50 * 2 ** 30))
  })

  it('lets a person only be stricter with their agent', async () => {
    const { kept } = serve()
    renderApp('/agents/w-1/settings')
    const files = await screen.findByRole('combobox', { name: 'Can send files' })
    await waitFor(() => expect(files).toHaveTextContent('With your approval'))
    await userEvent.click(files)
    expect(screen.getByRole('option', { name: 'Yes' })).toHaveAttribute('aria-disabled', 'true')
    await userEvent.keyboard('{Escape}')
    await choose(files, 'No')
    await waitFor(() => expect(kept.calls).toContain('PATCH /api/v1/workspaces/w-1 {"files":"none"}'))
  })

  it('compares rules and writes sizes', () => {
    expect(stricter('free', 'ask')).toBe('ask')
    expect(stricter('none', 'ask')).toBe('none')
    expect([0, 1536, 25 * 2 ** 20, 2 ** 30].map(sizeText)).toEqual(['0 B', '1.5 KB', '25 MB', '1 GB'])
  })
})
