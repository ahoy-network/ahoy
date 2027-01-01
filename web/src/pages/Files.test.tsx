import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Draft, FilePolicy, Room } from '@/lib/api'
import { Attachments, sizeText, stricter } from '@/lib/files'
import { openPdf } from '@/lib/pdf'
import { FakeRoom } from '@/test/room'
import { choose, json, makeMe, renderApp } from '@/test/utils'

// jsdom draws nothing: what draws a PDF is tried in a browser.
vi.mock('@/lib/pdf', () => ({ openPdf: vi.fn() }))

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
    if (key === 'GET /api/v1/bots/runners') return json([])
    if (key === 'GET /api/v1/bots/runs') return json([])
    if (url.pathname.startsWith('/api/v1/rooms/r-1/messages')) return talk.answer(method, path, body)!
    const routes: Record<string, () => Response> = {
      '/api/v1/me': () => json(makeMe({ permissions: PERMISSIONS })),
      '/api/v1/files/policy': () => json(kept.policy),
      '/api/v1/files/space': () => json({ used_bytes: 3 * 2 ** 30 }),
      '/api/v1/rooms/r-1': () => json(launch),
      '/api/v1/admin/rooms/creation': () => json({ who: 'everyone', people: [] }),
      '/api/v1/workspaces/w-1': () => json(desk),
      '/api/v1/drafts': () => list(...kept.drafts),
      '/api/v1/unread': () => json({ items: [] }),
      '/api/v1/exchanges': () => json({ items: [] }),
    }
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
    expect(await screen.findByRole('img', { name: 'shot.png' })).toHaveAttribute('src', '/api/v1/files/f-1/thumbnail')
    expect(screen.getByRole('link', { name: /Download page.html/ })).toHaveAttribute('download', 'page.html')
    expect(screen.queryByRole('button', { name: 'Attach files' })).not.toBeInTheDocument()
  })

  const shot = (n: number) => ({ id: `p-${n}`, name: `${n}.png`, size: 9, type: 'image/png', width: 640, height: 480 })

  it('shows many pictures together, and goes from one to those of the conversation', async () => {
    const { talk } = serve()
    talk.say('before', { files: [shot(0)] })
    talk.say('many', { files: [1, 2, 3, 4, 5].map(shot) })
    renderApp('/rooms/r-1')
    const many = await screen.findByRole('list', { name: '5 pictures' })
    expect(within(many).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual([
      'Open 1.png',
      'Open 2.png',
      'Open 3.png',
      'Open 4.png and 1 more',
    ])
    await userEvent.click(within(many).getByRole('button', { name: 'Open 1.png' }))
    const viewer = screen.getByRole('dialog', { name: '1.png' })
    expect(viewer).toHaveTextContent('2 of 6')
    await userEvent.click(within(viewer).getByRole('button', { name: 'Next' }))
    expect(viewer).toHaveAccessibleName('2.png')
    await userEvent.keyboard('{ArrowLeft}{ArrowLeft}')
    expect(viewer).toHaveAccessibleName('0.png')
    expect(within(viewer).queryByRole('button', { name: 'Previous' })).not.toBeInTheDocument()
    expect(within(viewer).getByRole('link', { name: 'Download 0.png' })).toHaveAttribute('href', '/api/v1/files/p-0/content')
    await userEvent.click(within(viewer).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('opens a PDF here, and says when it cannot', async () => {
    const { talk } = serve()
    talk.say('read', { files: [{ id: 'f-1', name: 'plan.pdf', size: 9 }] })
    vi.stubGlobal('IntersectionObserver', class { observe() {} disconnect() {} })
    vi.mocked(openPdf).mockResolvedValueOnce({ pages: 2, shape: async () => 1.4, draw: async () => {} })
    renderApp('/rooms/r-1')
    expect(await screen.findByRole('link', { name: 'Download plan.pdf, 9 B' })).toHaveAttribute('download', 'plan.pdf')
    await userEvent.click(screen.getByRole('button', { name: 'Open plan.pdf' }))
    expect(await screen.findByText('1 of 2')).toBeInTheDocument()
    expect(vi.mocked(openPdf).mock.calls[0]![0]).toBe('/api/v1/files/f-1/content')
    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    vi.mocked(openPdf).mockRejectedValueOnce(new Error('broken'))
    await userEvent.click(screen.getByRole('button', { name: 'Open plan.pdf' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('This PDF cannot be shown here.')
  })

  it('has everything that was sent beside the conversation', async () => {
    const { talk } = serve()
    const root = talk.say('look', { files: [shot(1), { id: 'f-1', name: 'plan.pdf', size: 9 }] })
    talk.say('in a thread', { thread_id: root.id, files: [shot(2)] })
    renderApp('/rooms/r-1?details')
    const all = await screen.findByRole('region', { name: 'Photos and files' })
    const photos = await within(all).findByRole('list', { name: 'Photos' })
    expect(within(photos).getAllByRole('img').map((i) => i.getAttribute('alt'))).toEqual(['2.png', '1.png'])
    await userEvent.click(within(photos).getByRole('button', { name: 'Open 1.png' }))
    expect(screen.getByRole('dialog', { name: '1.png' })).toHaveTextContent('1 of 2')
    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    await userEvent.click(within(all).getByRole('button', { name: 'Files' }))
    expect(within(all).getByRole('button', { name: 'Open plan.pdf' })).toBeInTheDocument()
  })

  it('asks on a phone where the files are, and shows a picture before it goes', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('coarse'), addEventListener() {}, removeEventListener() {} }))
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:1', revokeObjectURL() {} }))
    serve()
    renderApp('/rooms/r-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Attach files' }))
    const sheet = screen.getByRole('dialog', { name: 'Attach' })
    expect(within(sheet).getAllByRole('listitem').map((i) => i.textContent)).toEqual(['Photos', 'Camera', 'Document'])
    await userEvent.click(within(sheet).getByRole('button', { name: 'Photos' }))
    expect(sheet).not.toBeInTheDocument()
    await userEvent.upload(screen.getByLabelText('Photos'), new File(['x'], 'cat.png', { type: 'image/png' }))
    const chosen = await screen.findByRole('list', { name: 'Files to send' })
    expect(chosen.querySelector('img')).toHaveAttribute('src', 'blob:1')
  })
})

describe('files an agent wants to send', () => {
  it('waits for its owner, who sees the file and who gets it', async () => {
    const { kept } = serve({ drafts: [wanted] })
    renderApp('/activity?show=needs')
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
    renderApp('/activity?show=needs')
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
