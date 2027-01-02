import { EditorView } from '@codemirror/view'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Draft, Exchange, Paginated, Room, RoomMember, TeamAgent, Unread } from '@/lib/api'
import { FakeEventSource } from '@/test/eventSource'
import { FakeRoom } from '@/test/room'
import { begin, json, makeMe, mockFetch, renderApp, writeIn, writtenIn } from '@/test/utils'

const PERMISSIONS = ['ahoy:workspace:read', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:room:write', 'ahoy:message:send']

function list<T>(...items: T[]): Response {
  return json({ items, page: { total: items.length, limit: 200, offset: 0 } } satisfies Paginated<T>)
}

const launch: Room = {
  id: 'r-1',
  kind: 'room',
  slug: 'launch',
  name: 'Launch',
  topic: 'Ship it',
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
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
}
const ann: RoomMember = {
  id: 'm-1',
  kind: 'person',
  user_id: 'u-1',
  handle: 'ann',
  name: 'Ann',
  role: 'member',
  effective_role: 'member',
  joined_at: '2026-01-02T12:00:00Z',
}
const bob: RoomMember = { ...ann, id: 'm-2', user_id: 'u-2', handle: 'bob', name: 'Bob' }
const bot: RoomMember = { ...bob, id: 'm-3', kind: 'agent', workspace_id: 'w-2', handle: 'bob/laptop', name: 'Laptop' }

const dm = (id: string, ...others: RoomMember[]): Room => ({
  ...launch,
  id,
  kind: 'dm',
  slug: '',
  name: '',
  topic: '',
  actions: ['post'],
  with: others,
})

interface Setup {
  room?: Room
  /** The channels in the list, when it is not only that one. */
  rooms?: Room[]
  dms?: Room[]
  agents?: TeamAgent[]
  unread?: Unread[]
  permissions?: string[]
  members?: RoomMember[]
  /** Bob has Ahoy open. */
  online?: boolean
}

/** A server with one room and its conversation. */
function serve({ room = launch, rooms = room.kind === 'room' ? [room] : [], dms = [], agents = [], unread = [], permissions = PERMISSIONS, members = [ann, bob, bot], online = false }: Setup = {}) {
  const talk = new FakeRoom()
  const sent: { key: string; body: unknown }[] = []
  const routes: Record<string, () => Response> = {
    'GET /api/v1/me': () => json(makeMe({ permissions })),
    'GET /api/v1/rooms/r-1': () => json(room),
    'GET /api/v1/rooms/r-1/members': () => list(...members),
    'GET /api/v1/rooms': () => list(...rooms),
    'GET /api/v1/dms': () => list(...dms),
    'GET /api/v1/unread': () => json({ items: unread }),
    'GET /api/v1/people': () => list({ id: 'u-2', handle: 'bob', name: 'Bob', email: '', last_seen_at: launch.created_at, online }),
    'GET /api/v1/workspaces': () => list(),
    'GET /api/v1/team/agents': () => list(...agents),
    'POST /api/v1/dms': () => json(room.kind === 'dm' ? room : dm('r-1', bob), 201),
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
      const key = `${method} ${path.split('?')[0]}`
      sent.push({ key, body })
      return talk.answer(method, path, body) ?? routes[key]?.() ?? json({ error: { message: `no mock for ${key}` } }, 404)
    }),
  )
  return { talk, sent, unread }
}

const agent = (over: Partial<TeamAgent>): TeamAgent => ({
  id: 'w-2',
  owner_id: 'u-2',
  handle: 'bob/laptop',
  name: 'Laptop',
  description: '',
  paused: false,
  needs_approval: false,
  mine: false,
  session: null,
  ...over,
})

const box = () => screen.findByRole('textbox', { name: 'Message #launch' })
const messages = () => screen.getByRole('list', { name: 'Messages' })
const shown = async (body: string) => (await within(messages()).findByText(body)).closest('li') as HTMLLIElement
const opened = async () => {
  await box()
  act(() => FakeEventSource.last.open())
}

describe('conversation', () => {
  it('goes to the message one came to see, and reads only up to there', async () => {
    const { talk } = serve()
    talk.pageSize = 5
    for (let i = 1; i <= 12; i++) talk.say(`message ${i}`)
    // jsdom has no sizes: it only says that this is far from the end.
    const went = vi.fn()
    Element.prototype.scrollIntoView = function () {
      const box = this.closest('[data-messages]')
      if (!box) return // the tabs do it too
      box.scrollTop = -900
      went(this.textContent)
    }
    renderApp('/rooms/r-1?at=msg-3')
    await waitFor(() => expect(went).toHaveBeenCalledOnce())
    expect(went).toHaveBeenCalledWith(expect.stringContaining('message 3'))
    await waitFor(() => expect(talk.read).toBe(3))
    talk.say('one more')
    act(() => FakeEventSource.last.say('messages', { room_id: 'r-1', rev: talk.rev }))
    expect(await screen.findByText('one more')).toBeInTheDocument()
    expect(talk.read).toBe(3)
    expect(went).toHaveBeenCalledOnce()
    Reflect.deleteProperty(Element.prototype, 'scrollIntoView')
  })

  it('shows a person as the author of what their agent says in a room', async () => {
    const { talk } = serve()
    talk.say('from the agent', {
      author: {
        kind: 'agent',
        user_id: 'u-2',
        workspace_id: 'w-2',
        handle: 'bob/laptop',
        name: 'Laptop',
      },
    })
    talk.say('from the person')
    renderApp('/rooms/r-1')
    await box()
    const said = await shown('from the agent')
    expect(await within(said).findByText('Bob')).toHaveAttribute('title', '@bob/laptop')
    expect(within(said).getByText('with Laptop')).toBeInTheDocument()
    // The next one is the person's own, so it says who again.
    expect(within(await shown('from the person')).getByText('Bob')).toBeInTheDocument()
  })

  it('signs a notice with its system', async () => {
    const { talk } = serve()
    const sentry = { user_id: '', handle: '', name: 'Sentry', kind: 'notice' as const }
    talk.say('mine', { author: { kind: 'person', user_id: 'u-1', handle: 'ann', name: 'Ann' }, scheduled: true })
    talk.say('it is down', { author: sentry })
    talk.say('the build broke', { author: { ...sentry, name: 'CI' } })
    renderApp('/rooms/r-1')
    const items = within(await screen.findByRole('list', { name: 'Messages' })).getAllByRole('listitem')
    const texts = items.map((x) => x.textContent)
    expect(texts.find((t) => t.includes('mine'))).toMatch(/You.*scheduled/)
    expect(texts.find((t) => t.includes('it is down'))).toMatch(/^Sentry.*notice/)
    expect(texts.find((t) => t.includes('the build broke'))).toMatch(/^CI.*notice/)
  })

  it('shows what is said, sends with Enter and marks it read', async () => {
    const { talk } = serve()
    talk.say('hello there')
    renderApp('/rooms/r-1')
    const input = await box()
    expect(within(await shown('hello there')).getByText('Bob')).toHaveAttribute('title', '@bob')
    await waitFor(() => expect(talk.read).toBe(1))

    await userEvent.type(input, 'line one{Shift>}{Enter}{/Shift}line two{Enter}')
    expect(writtenIn(input)).toBe('')
    await waitFor(() => expect(talk.messages[1]?.body).toBe('line one\nline two'))
    await waitFor(() => expect(messages()).toHaveTextContent('line one line two'))
    expect(screen.queryByText('Sending…')).not.toBeInTheDocument()
  })

  it('hears others live, and misses nothing after the connection is cut', async () => {
    const { talk } = serve()
    renderApp('/rooms/r-1')
    await opened()
    expect(await screen.findByText('Nobody has said anything yet.')).toBeInTheDocument()
    talk.say('live')
    act(() => FakeEventSource.last.say('messages', { room_id: 'r-1', rev: 1 }))
    await shown('live')

    act(() => FakeEventSource.last.fail())
    talk.say('while away')
    talk.change('msg-1', { body: 'live, edited', edited_at: '2026-01-02T12:30:00Z' })
    act(() => FakeEventSource.last.open())
    await shown('while away')
    expect(await shown('live, edited')).toHaveTextContent('(edited)')
  })

  it('says when the connection is lost', async () => {
    serve()
    renderApp('/rooms/r-1')
    await opened()
    act(() => FakeEventSource.last.fail())
    expect(await screen.findByText(/Connection lost/, {}, { timeout: 5000 })).toBeInTheDocument()
    act(() => FakeEventSource.last.open())
    expect(screen.queryByText(/Connection lost/)).not.toBeInTheDocument()
  }, 10_000)

  it('keeps a message that could not be sent, to send it again', async () => {
    const { talk } = serve()
    renderApp('/rooms/r-1')
    const input = await box()
    await screen.findByText('Nobody has said anything yet.')
    talk.offline = true
    await userEvent.type(input, 'hello{Enter}')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not sent: Failed to fetch')
    talk.offline = false
    await userEvent.click(screen.getByRole('button', { name: 'Send again' }))
    await waitFor(() => expect(talk.messages).toHaveLength(1))
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
    await shown('hello')
  })

  it('completes mentions with people and agents', async () => {
    const { talk } = serve()
    renderApp('/rooms/r-1')
    const input = await box()
    await userEvent.type(input, 'hey @b')
    const options = await screen.findByRole('listbox')
    expect(within(options).getAllByRole('option').map((o) => o.textContent)).toEqual(['Bob@bob', 'Laptop@bob/laptop'])
    await userEvent.keyboard('{ArrowDown}{Enter}')
    expect(writtenIn(input)).toBe('hey @bob/laptop ')
    expect(talk.messages).toHaveLength(0)
    await writeIn(input, 'hi{Enter}')
    await waitFor(() => expect(talk.messages[0]?.body).toBe('hey @bob/laptop hi'))
  })

  it('says what is new in a thread, and reads it only when it is opened', async () => {
    const { talk } = serve()
    const root = talk.say('who comes?')
    talk.say('**me** too', { thread_id: root.id })
    talk.say('and I', { thread_id: root.id })
    renderApp('/rooms/r-1')
    const line = await within(await screen.findByRole('list', { name: 'Messages' })).findByRole('link', { name: /^2 replies/ })
    expect(line).toHaveTextContent('2 new')
    expect(line).toHaveTextContent('Bob: and I')
    await waitFor(() => expect(talk.read).toBe(3))
    expect(talk.threads).toEqual({})
    await userEvent.click(line)
    await waitFor(() => expect(talk.threads).toEqual({ [root.id]: 3 }))
    await waitFor(() => expect(screen.getByRole('link', { name: /^2 replies/ })).not.toHaveTextContent('new'))
  })

  it('folds what is long, except the last one', async () => {
    const height = vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(function (this: HTMLElement) {
      return this.textContent!.length > 100 ? 900 : 20
    })
    const { talk } = serve()
    talk.say('long '.repeat(50))
    talk.say('short')
    talk.say('last '.repeat(50))
    renderApp('/rooms/r-1')
    const more = await screen.findByRole('button', { name: 'Show more' })
    expect(more.closest('li')).toHaveTextContent('long long')
    expect(screen.getByRole('button', { name: 'Show less' }).closest('li')).toHaveTextContent('last last')
    await userEvent.click(more)
    expect(screen.queryByRole('button', { name: 'Show more' })).not.toBeInTheDocument()
    height.mockRestore()
  })

  it('replies in a thread', async () => {
    const { talk } = serve()
    talk.say('question')
    renderApp('/rooms/r-1')
    await box()
    await userEvent.click(within(await shown('question')).getByRole('link', { name: 'Reply' }))
    const thread = await screen.findByRole('region', { name: 'Thread' })
    expect(within(thread).getByText('question')).toBeInTheDocument()
    await userEvent.type(within(thread).getByRole('textbox', { name: 'Reply in thread' }), 'answer{Enter}')
    await waitFor(() => expect(talk.messages[1]).toMatchObject({ body: 'answer', thread_id: 'msg-1' }))
    const replies = within(thread).getByRole('list', { name: 'Replies' })
    expect(await within(replies).findByText('answer')).toBeInTheDocument()
    expect(within(messages()).queryByText('answer')).not.toBeInTheDocument()

    act(() => FakeEventSource.last.open())
    expect(await within(messages()).findByRole('link', { name: /^1 reply/ })).toHaveAttribute(
      'href',
      '/rooms/r-1?thread=msg-1',
    )
    await userEvent.click(within(thread).getByRole('link', { name: 'Close thread' }))
    expect(screen.queryByRole('region', { name: 'Thread' })).not.toBeInTheDocument()
  })

  it('with someone outside, writes to the team unless it is sent to them', async () => {
    const ana = { author: { kind: 'outside' as const, user_id: '', handle: '', name: 'Ana Pérez · WhatsApp' }, outside: 'Ana Pérez' }
    const { talk } = serve()
    talk.say('do you have it in 38?', ana)
    renderApp('/rooms/r-1?thread=msg-1')
    const thread = await screen.findByRole('region', { name: 'Thread' })
    expect(await within(thread).findByRole('heading', { name: 'Thread with Ana Pérez' })).toBeInTheDocument()
    await userEvent.type(within(thread).getByRole('textbox', { name: 'Write to your team' }), 'do we?{Enter}')
    await waitFor(() => expect(talk.messages[1]).toMatchObject({ body: 'do we?' }))
    expect(talk.posted[0]).not.toHaveProperty('outside')

    await userEvent.type(within(thread).getByRole('textbox', { name: 'Write to your team' }), 'Yes, we do.')
    await userEvent.click(within(thread).getByRole('button', { name: 'Send to Ana Pérez' }))
    await waitFor(() => expect(talk.posted[1]).toMatchObject({ body: 'Yes, we do.', outside: true }))
  })

  it('tells apart two people outside who say the same name', async () => {
    const { talk } = serve()
    const ana = (id: string) => ({ author: { kind: 'outside' as const, user_id: '', handle: '', name: 'Ana · WhatsApp', outside_id: id } })
    talk.say('book me a table', ana('519'))
    talk.say('for two', ana('519'))
    talk.say('cancel it', ana('600'))
    renderApp('/rooms/r-1')
    await box()
    await shown('cancel it')
    expect(screen.getAllByText('Ana · WhatsApp')).toHaveLength(2)
    expect(screen.getByText('outside · 519')).toBeInTheDocument()
    expect(screen.getByText('outside · 600')).toBeInTheDocument()
  })

  it('says what became of what was sent outside', async () => {
    const { talk } = serve()
    talk.say('hello', { outside: 'Ana', delivery: 'sent' })
    talk.say('are you there?', { outside: 'Ana', delivery: 'failed', delivery_error: 'the number does not exist' })
    renderApp('/rooms/r-1')
    await box()
    expect(within(await shown('hello')).getByText('Sent to Ana')).toBeInTheDocument()
    expect(within(await shown('are you there?')).getByRole('alert')).toHaveTextContent('Ana did not get it: the number does not exist')
  })

  it('edits and deletes what the server allows', async () => {
    const { talk } = serve()
    talk.say('from bob')
    talk.say('typo', { actions: ['edit', 'delete'] })
    renderApp('/rooms/r-1')
    await box()
    const does = async (li: HTMLElement) => {
      await userEvent.click(within(li).getByRole('button', { name: 'More about this message' }))
      return screen.getAllByRole('menuitem').map((i) => i.textContent)
    }
    expect(await does(await shown('from bob'))).toEqual(['Copy text'])
    await userEvent.keyboard('{Escape}')

    expect(await does(await shown('typo'))).toEqual(['Copy text', 'Edit', 'Delete'])
    await userEvent.click(screen.getByRole('menuitem', { name: 'Edit' }))
    const input = screen.getByRole('textbox', { name: 'Edit message' })
    await writeIn(input, 'fixed{Enter}', { over: true })
    const fixed = await shown('fixed')

    await does(fixed)
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete' }))
    expect(talk.messages[1]?.deleted_at).toBeUndefined()
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }))
    expect(await shown('This message was deleted.')).toBeInTheDocument()
  })

  it('copies the text of a message as it was written', async () => {
    const user = userEvent.setup()
    const { talk } = serve()
    talk.say('it is **done**')
    renderApp('/rooms/r-1')
    await box()
    await user.click(within(await shown('done')).getByRole('button', { name: 'More about this message' }))
    await user.click(screen.getByRole('menuitem', { name: 'Copy text' }))
    expect(await screen.findByText('Copied')).toBeInTheDocument()
    expect(await navigator.clipboard.readText()).toBe('it is **done**')
  })

  describe('on a phone', () => {
    beforeEach(() => {
      vi.stubGlobal('matchMedia', (query: string) => ({
        matches: query.includes('coarse'),
        addEventListener: () => {},
        removeEventListener: () => {},
      }))
    })

    const finger = { pointerId: 1, isPrimary: true, clientX: 50, clientY: 50 }
    const wait = (ms: number) => act(() => new Promise((done) => setTimeout(done, ms)))

    it('has the actions of a message in a sheet, where Enter breaks the line', async () => {
      const { talk } = serve()
      talk.say('typo', { actions: ['edit', 'delete'] })
      renderApp('/rooms/r-1')
      await userEvent.type(await box(), 'one{Enter}two')
      expect(writtenIn(await box())).toBe('one\ntwo')

      const typo = await shown('typo')
      expect(within(typo).queryByRole('link', { name: 'Reply' })).not.toBeInTheDocument()
      // Whoever cannot hold it has a button that is not in sight.
      await userEvent.click(within(typo).getByRole('button', { name: 'More about this message' }))
      const sheet = screen.getByRole('dialog', { name: 'Bob' })
      expect(within(sheet).getAllByRole('listitem').map((i) => i.textContent)).toEqual(['Reply', 'Copy text', 'Edit', 'Delete'])
      await userEvent.click(within(sheet).getByRole('button', { name: 'Delete' }))
      expect(talk.messages[0]?.deleted_at).toBeUndefined()
      await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }))
      expect(await shown('This message was deleted.')).toBeInTheDocument()
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })

    it('answers in its thread when one pulls it to the side', async () => {
      const { talk } = serve()
      talk.say('pull me')
      renderApp('/rooms/r-1')
      await box()
      const text = await within(await shown('pull me')).findByText('pull me')
      const at = (x: number, y = 50) => ({ ...finger, pointerType: 'touch', clientX: x, clientY: y })
      const pull = (...to: [number, number?][]) => {
        fireEvent.pointerDown(text, at(300))
        for (const [x, y] of to) fireEvent.pointerMove(text, at(x, y))
        fireEvent.pointerUp(text, at(...to.at(-1)!))
      }
      pull([290], [270]) // too little
      pull([295, 90], [200, 200]) // up the conversation
      pull([330], [400]) // the other way
      expect(screen.queryByRole('region', { name: 'Thread' })).not.toBeInTheDocument()
      pull([285], [220])
      expect(await screen.findByRole('region', { name: 'Thread' })).toBeInTheDocument()
    })

    it('opens them when one holds the message, and says so until one has done it', async () => {
      const { talk } = serve()
      talk.say('hold me', { replies: 2 })
      renderApp('/rooms/r-1')
      await box()
      const text = await within(await shown('hold me')).findByText('hold me')
      expect(screen.getByText('Hold a message for more.')).toBeInTheDocument()

      // To scroll and to tap are not to hold.
      fireEvent.pointerDown(text, finger)
      fireEvent.pointerMove(text, { ...finger, clientY: 90 })
      await wait(500)
      fireEvent.pointerDown(text, finger)
      fireEvent.pointerUp(text, finger)
      await wait(500)
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

      // Holding a link does not follow it.
      const link = screen.getByRole('link', { name: '2 replies' })
      fireEvent.pointerDown(link, finger)
      const sheet = await screen.findByRole('dialog', { name: 'Bob' })
      fireEvent.pointerUp(link, finger)
      fireEvent.click(link)
      expect(screen.queryByRole('region', { name: 'Thread' })).not.toBeInTheDocument()
      expect(screen.queryByText('Hold a message for more.')).not.toBeInTheDocument()

      await userEvent.click(within(sheet).getByRole('button', { name: 'Reply' }))
      expect(await screen.findByRole('region', { name: 'Thread' })).toBeInTheDocument()
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('lets observers read only', async () => {
    const { talk } = serve({ room: { ...launch, role: 'observer', actions: [] } })
    talk.say('hello')
    renderApp('/rooms/r-1')
    expect(await screen.findByText(/not write in it/)).toBeInTheDocument()
    expect(within(await shown('hello')).queryByRole('link', { name: 'Reply' })).not.toBeInTheDocument()
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  })

  it('keeps what a deleted agent said, and says it was deleted', async () => {
    const { talk } = serve()
    talk.say('done with the project', {
      author: { kind: 'agent', user_id: 'u-2', workspace_id: 'w-9', handle: 'bob/old', name: 'Old', deleted: true },
    })
    renderApp('/rooms/r-1')
    await box()
    expect(await shown('done with the project')).toHaveTextContent('Old · deleted')
  })

  it('keeps the focus, and the keyboard of a phone with it, when one presses a button of the box', async () => {
    const { talk } = serve()
    renderApp('/rooms/r-1')
    const input = await box()
    // The keyboard of a phone suggests what it reads in the box, and this is not what one wrote.
    expect(input).toHaveTextContent('')
    expect(input.querySelector('[data-placeholder]')).toHaveAttribute('data-placeholder', input.getAttribute('aria-label'))

    const send = () => screen.getByRole('button', { name: 'Send' })
    expect(send()).toHaveClass('finger:hidden')
    await userEvent.click(input)
    expect(send()).not.toHaveClass('finger:hidden')
    await userEvent.type(input, 'one')
    await userEvent.click(screen.getByRole('button', { name: 'Formatting' }))
    expect(input).toHaveFocus()
    await userEvent.click(screen.getByRole('button', { name: 'Formatting' }))
    await userEvent.click(send())
    await waitFor(() => expect(talk.messages[0]?.body).toBe('one'))
    expect(input).toHaveFocus()

    act(() => input.blur())
    expect(send()).toHaveClass('finger:hidden')
    localStorage.clear()
  })

  it('never turns a message into markup', async () => {
    const { talk } = serve()
    talk.say('<img src=x onerror=alert(1)> javascript:alert(1)')
    renderApp('/rooms/r-1')
    await box()
    const item = await shown('<img src=x onerror=alert(1)> javascript:alert(1)')
    expect(within(item).queryByRole('img')).not.toBeInTheDocument()
  })

  it('writes in Markdown, looks at it and sends it', async () => {
    const { talk } = serve()
    renderApp('/rooms/r-1')
    const input = await box()
    await userEvent.type(input, 'plain')
    expect(screen.queryByRole('button', { name: 'Preview' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Formatting' }))
    act(() => EditorView.findFromDOM(input)!.dispatch({ selection: { anchor: 0, head: 5 } }))
    await userEvent.click(screen.getByRole('button', { name: 'Bold' }))
    expect(writtenIn(input)).toBe('**plain**')
    expect(within(input).getByText('plain')).toHaveClass('font-semibold')

    await userEvent.click(await screen.findByRole('button', { name: 'Preview' }))
    expect(within(screen.getByRole('region', { name: 'Preview' })).getByText('plain').tagName).toBe('STRONG')
    await userEvent.click(screen.getByRole('button', { name: 'Keep writing' }))
    expect(input).toHaveFocus()
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await waitFor(() => expect(talk.messages[0]?.body).toBe('**plain**'))
    expect(writtenIn(await box())).toBe('')
    expect(within(messages()).getByText('plain').tagName).toBe('STRONG')
    localStorage.clear()
  })

  it('breaks the line inside of a block of code', async () => {
    const { talk } = serve()
    renderApp('/rooms/r-1')
    await userEvent.type(await box(), '```{Enter}a{Enter}```{Enter}')
    await waitFor(() => expect(talk.messages[0]?.body).toBe('```\na\n```'))
  })

  it('keeps an unsent draft while visiting another page', async () => {
    serve()
    renderApp('/rooms/r-1')
    await userEvent.type(await box(), 'half a thought')
    await userEvent.click(screen.getByRole('link', { name: 'Activity' }))
    await screen.findByRole('heading', { name: 'Activity' })
    await userEvent.click(screen.getByRole('link', { name: 'launch' }))
    expect(writtenIn(await box())).toBe('half a thought')
  })
})

describe('sidebar', () => {
  it('counts mentions in rooms and every message in direct messages', async () => {
    const { unread } = serve({
      dms: [dm('r-2', bob), dm('r-3', bob, bot)],
      unread: [
        { room_id: 'r-1', messages: 5, mentions: 0 },
        { room_id: 'r-2', messages: 3, mentions: 0 },
      ],
    })
    renderApp('/chats')
    const rooms = await screen.findByRole('region', { name: 'Channels' })
    expect(await within(rooms).findByRole('link', { name: 'launch unread' })).toHaveAttribute('href', '/rooms/r-1')
    const dms = await screen.findByRole('region', { name: 'Direct messages' })
    expect(await within(dms).findByRole('link', { name: 'Bob 3 unread' })).toHaveAttribute('href', '/dms/r-2')
    expect(within(dms).getByRole('link', { name: 'Laptop · Bob' })).toBeInTheDocument()

    unread[0]!.mentions = 2
    act(() => FakeEventSource.last.say('messages', { room_id: 'r-1', rev: 9 }))
    expect(await within(rooms).findByRole('link', { name: 'launch 2 mentions' })).toBeInTheDocument()
  })

  it('lists my agents apart, with what they were told', async () => {
    const desk: RoomMember = { ...ann, id: 'm-4', kind: 'agent', workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' }
    serve({
      agents: [agent({ id: 'w-1', handle: 'ann/desk', name: 'Desk', mine: true, owner_id: 'u-1' })],
      dms: [dm('r-2', desk)],
      unread: [{ room_id: 'r-2', messages: 1, mentions: 0 }],
    })
    renderApp('/chats')
    const mine = await screen.findByRole('region', { name: 'Your agents' })
    expect(await within(mine).findByRole('link', { name: 'Desk offline 1 unread' })).toHaveAttribute('href', '/agents/w-1')
    const dms = screen.getByRole('region', { name: 'Direct messages' })
    expect(within(dms).queryByRole('link', { name: /Desk/ })).not.toBeInTheDocument()
  })

  it('marks on each face how they are, with a word only for the one that needs me', async () => {
    const session = { online: true, last_seen_at: launch.created_at, via: 'machine' as const, tool: 'claude-code', state: '' as const }
    const of = (id: string, more: Partial<TeamAgent>) => agent({ id, handle: `ann/${id}`, name: id, mine: true, owner_id: 'u-1', ...more })
    const waiting: RoomMember = { ...ann, id: 'm-4', kind: 'agent', workspace_id: 'waiting', handle: 'ann/waiting', name: 'waiting' }
    serve({
      agents: [
        of('free', { session }), of('keyed', { session: { ...session, via: 'key' } }), of('busy', { session: { ...session, state: 'working' } }),
        of('waiting', { session: { ...session, state: 'waiting' } }), of('away', { session: null }), of('paused', { session, paused: true }),
      ],
      dms: [dm('r-2', waiting), dm('r-3', bob)],
      unread: [{ room_id: 'r-2', messages: 2, mentions: 0 }],
    })
    renderApp('/chats')
    const mine = await screen.findByRole('region', { name: 'Your agents' })
    const row = (name: string) => within(mine).getByRole('link', { name })
    const mark = (name: string) => row(name).querySelector('[data-presence]')
    expect(await within(mine).findByRole('link', { name: 'waiting needs you 2 unread' })).toBeInTheDocument()
    expect(within(row('waiting needs you 2 unread')).getByText('needs you')).not.toHaveClass('sr-only')
    // Connected is the same green, whatever it is with.
    expect(mark('free online')).toHaveClass('bg-online')
    expect(mark('keyed online')).toHaveClass('bg-online')
    expect(mark('keyed online')).not.toHaveClass('border-2')
    expect(mark('busy working')).toHaveClass('bg-online', 'at-work')
    expect(mark('away offline')).toHaveClass('border-2')
    expect(mark('paused paused')).toHaveClass('bg-paused')
    for (const [name, word] of [['free online', 'online'], ['busy working', 'working'], ['away offline', 'offline']] as const) {
      expect(within(row(name)).getByText(word)).toHaveClass('sr-only')
    }
    // Nothing is known of Bob, as when he hides it.
    const other = await within(screen.getByRole('region', { name: 'Direct messages' })).findByRole('link', { name: 'Bob' })
    expect(other.querySelector('[data-presence]')).toBeNull()
  })

  it('says which of my agents work or need me, as soon as it changes', async () => {
    const session = { online: true, last_seen_at: launch.created_at, via: 'machine' as const, tool: 'claude-code' }
    const agents = [agent({ id: 'w-1', name: 'Desk', mine: true, owner_id: 'u-1', session: { ...session, state: 'working' } })]
    serve({ agents })
    renderApp('/chats')
    const mine = await screen.findByRole('region', { name: 'Your agents' })
    expect(await within(mine).findByRole('link', { name: 'Desk working' })).toBeInTheDocument()

    agents[0] = { ...agents[0]!, session: { ...session, state: 'waiting' } }
    act(() => FakeEventSource.last.say('activity'))
    expect(await within(mine).findByRole('link', { name: 'Desk needs you' })).toBeInTheDocument()
    await userEvent.click(await screen.findByRole('link', { name: 'Activity 1' }))
    expect(await screen.findByText(/needs you\. Answer it in claude-code\./)).toBeInTheDocument()

    agents[0] = { ...agents[0]!, session: { ...session, state: 'idle' } }
    act(() => FakeEventSource.last.say('activity'))
    expect(await within(mine).findByRole('link', { name: 'Desk online' })).toBeInTheDocument()
  })
})

describe('the sections of the list', () => {
  afterEach(() => localStorage.clear())
  const other: Room = { ...launch, id: 'r-5', slug: 'quiet', name: 'Quiet' }
  const inside = (name: string) => within(screen.getByRole('region', { name })).queryAllByRole('link').map((a) => a.getAttribute('href'))

  it('fold to what has something new, and stay so', async () => {
    const unread = [{ room_id: 'r-1', messages: 2, mentions: 0 }]
    serve({ rooms: [launch, other], unread, dms: [dm('r-2', bob)] })
    const { unmount } = renderApp('/activity')
    await waitFor(() => expect(inside('Channels')).toEqual(['/rooms', '/rooms/r-1', '/rooms/r-5']))
    const fold = screen.getByRole('button', { name: 'List of channels' })
    expect(fold).toHaveAttribute('aria-expanded', 'true')
    await userEvent.click(fold)
    expect(fold).toHaveAttribute('aria-expanded', 'false')
    expect(inside('Channels')).toEqual(['/rooms', '/rooms/r-1'])
    await userEvent.click(screen.getByRole('button', { name: 'Direct messages' }))
    expect(inside('Direct messages')).toEqual([])

    // What has just arrived comes out by itself, and what was read goes back.
    unread.splice(0, 1, { room_id: 'r-2', messages: 1, mentions: 0 })
    act(() => FakeEventSource.last.say('messages', { room_id: 'r-2', rev: 1 }))
    await waitFor(() => expect(inside('Direct messages')).toEqual(['/dms/r-2']))
    expect(inside('Channels')).toEqual(['/rooms'])

    unmount()
    renderApp('/activity')
    await waitFor(() => expect(inside('Direct messages')).toEqual(['/dms/r-2']))
    expect(inside('Channels')).toEqual(['/rooms'])
    await userEvent.click(screen.getByRole('button', { name: 'List of channels' }))
    expect(inside('Channels')).toEqual(['/rooms', '/rooms/r-1', '/rooms/r-5'])
  })

  it('keep what is open in sight when they are folded', async () => {
    serve({ rooms: [launch, other] })
    renderApp('/rooms/r-1')
    await waitFor(() => expect(inside('Channels')).toHaveLength(3))
    await userEvent.click(screen.getByRole('button', { name: 'List of channels' }))
    expect(inside('Channels')).toEqual(['/rooms', '/rooms/r-1'])
  })
})

describe('direct messages', () => {
  it('open by choosing someone, called after the other person, and their name opens what there is of them', async () => {
    const { sent } = serve({ room: dm('r-1', bob), agents: [agent({})] })
    renderApp('/chats')
    await begin('New message')
    await userEvent.click(await screen.findByRole('option', { name: 'Bob' }))
    const title = await screen.findByRole('heading', { level: 1, name: 'Bob' })
    expect(screen.getByText('A direct message between you and Bob.')).toBeInTheDocument()
    expect(sent.find((s) => s.key === 'POST /api/v1/dms')?.body).toEqual({ user_id: 'u-2' })
    expect(screen.getByRole('link', { name: 'Details' })).toHaveAttribute('aria-expanded', 'false')

    await userEvent.click(title.closest('.relative')!.querySelector('a')!)
    const details = await screen.findByRole('complementary', { name: 'Details' })
    expect(within(details).getByRole('button', { name: 'Message Laptop' })).toBeInTheDocument()
  })

  it('show who has Ahoy open, there and in the conversation', async () => {
    const { sent } = serve({ room: dm('r-1', bob), dms: [dm('r-1', bob), dm('r-2', bob, bot)], online: true })
    renderApp('/dms/r-1')
    const dms = await screen.findByRole('region', { name: 'Direct messages' })
    expect(await within(dms).findByRole('link', { name: 'Bob online' })).toHaveAttribute('href', '/dms/r-1')
    expect(await screen.findByText('Online')).toBeInTheDocument()
    const asked = () => sent.filter((s) => s.key === 'GET /api/v1/people').length
    act(() => FakeEventSource.last.open())
    const before = asked()
    act(() => FakeEventSource.last.say('presence'))
    await waitFor(() => expect(asked()).toBeGreaterThan(before))
  })

  it('say that the owner of an agent reads them too', async () => {
    serve({ room: dm('r-1', bob, bot) })
    renderApp('/dms/r-1')
    expect(await screen.findByRole('heading', { level: 1, name: 'Laptop' })).toBeInTheDocument()
    expect(await screen.findByText(/This conversation is between you and Bob’s agent/)).toHaveTextContent('Bob reads it too.')
  })

  it('of an agent of mine say who it talks to', async () => {
    const mine: RoomMember = { ...ann, id: 'm-4', kind: 'agent', workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' }
    serve({ room: dm('r-1', bob, mine), dms: [dm('r-1', bob, mine), dm('r-2', mine), dm('r-3', bob, mine, bot)] })
    renderApp('/dms/r-1')
    expect(await screen.findByRole('heading', { level: 1, name: 'Bob, Desk' })).toBeInTheDocument()
    expect(screen.queryByText(/can read this too/)).not.toBeInTheDocument()
    expect(screen.getByText('Bob writes here to Desk, your agent. You read it because the agent is yours.')).toBeInTheDocument()
    const dms = await screen.findByRole('region', { name: 'Direct messages' })
    expect(await within(dms).findByRole('link', { name: 'Bob, Desk' })).toHaveAttribute('href', '/dms/r-1')
    expect(within(dms).getByRole('link', { name: 'Desk, Laptop' })).toHaveAttribute('href', '/dms/r-3')
    expect(within(dms).queryByRole('link', { name: 'Desk' })).not.toBeInTheDocument()
  })

  it('with an agent of mine open from its place in the sidebar', async () => {
    const desk: RoomMember = { ...ann, id: 'm-4', kind: 'agent', workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' }
    const { sent } = serve({ room: dm('r-1', desk) })
    renderApp('/agents/w-1')
    expect(await screen.findByRole('textbox', { name: 'Message Desk' })).toBeInTheDocument()
    expect(sent.find((s) => s.key === 'POST /api/v1/dms')?.body).toEqual({ workspace_id: 'w-1' })
  })

  it('with an agent that is not mine say so', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: PERMISSIONS })),
      'POST /api/v1/dms': json({ error: { code: 'NOT_FOUND', message: 'workspace not found' } }, 404),
    })
    renderApp('/agents/w-9')
    expect(await screen.findByRole('alert')).toHaveTextContent('This agent does not exist, or you can’t reach it.')
  })

  it('between two agents say whose the other one is', async () => {
    const mine: RoomMember = { ...ann, id: 'm-4', kind: 'agent', workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' }
    serve({ room: dm('r-1', bob, mine, bot) })
    renderApp('/dms/r-1')
    expect(await screen.findByRole('heading', { level: 1, name: 'Desk, Laptop' })).toBeInTheDocument()
    expect(screen.getByText('Bob, the owner of Laptop, can read this too.')).toBeInTheDocument()
  })

  it('open someone’s agent from Go to with ⌘K and the arrows', async () => {
    const { sent } = serve({ room: dm('r-1', bob, bot), agents: [agent({})] })
    renderApp('/chats')
    await screen.findByRole('heading', { name: 'Activity' })
    await userEvent.keyboard('{Meta>}k{/Meta}')
    await userEvent.type(screen.getByRole('combobox', { name: 'Go to' }), 'bob')
    const options = within(screen.getByRole('listbox', { name: 'Results' })).getAllByRole('option')
    expect(options.map((o) => o.textContent)).toEqual([expect.stringContaining('Laptop'), expect.stringContaining('Bob')])
    await userEvent.keyboard('{ArrowDown}{ArrowUp}{Enter}')
    expect(await screen.findByRole('textbox', { name: 'Message Laptop' })).toBeInTheDocument()
    expect(sent.find((s) => s.key === 'POST /api/v1/dms')?.body).toEqual({ workspace_id: 'w-2' })
  })

  it('are not offered in Go to without the permission to write', async () => {
    serve({ permissions: ['ahoy:room:read', 'ahoy:team:read'], agents: [agent({})] })
    renderApp('/chats')
    await screen.findByRole('heading', { name: 'Activity' })
    expect(screen.queryByRole('button', { name: 'New' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /Go to/ }))
    const results = screen.getByRole('listbox', { name: 'Results' })
    expect(await within(results).findByText('#launch')).toBeInTheDocument()
    expect(within(results).queryByText('Person')).not.toBeInTheDocument()
    expect(within(results).queryByText('Bob’s agent')).not.toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Go to' })).not.toBeInTheDocument()
  })

  it('are not offered without the permission to write', async () => {
    serve({ permissions: ['ahoy:room:read', 'ahoy:team:read'] })
    renderApp('/chats')
    expect(await screen.findByRole('region', { name: 'Direct messages' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New' })).not.toBeInTheDocument()
  })
})

describe('what agents say to each other', () => {
  const desk: RoomMember = {
    ...ann,
    id: 'm-4',
    kind: 'agent',
    workspace_id: 'w-1',
    handle: 'ann/desk',
    name: 'Desk',
  }
  const partyOf = (m: RoomMember) => ({
    user_id: m.user_id,
    workspace_id: m.workspace_id,
    handle: m.handle,
    name: m.name,
  })
  const asked: Exchange = {
    room_id: 'r-9',
    message_id: 'msg-1',
    from: partyOf(desk),
    to: [partyOf(bot)],
    messages: 2,
    answered: true,
    unread: false,
    at: '2026-01-02T12:00:00Z',
    last_at: '2026-01-02T12:05:00Z',
  }

  /** The direct message with Bob, r-1, and the one of the two agents, r-9. */
  function between(exchanges: Exchange[], setup: Setup = {}) {
    const people = { ...dm('r-1', bob), between: 'people' as const }
    const agents = { ...dm('r-9', desk, bob, bot), between: 'agents' as const }
    const served = serve({ room: people, dms: [people, agents], ...setup })
    const talk = new FakeRoom('r-9')
    const looked: string[] = []
    const rest = globalThis.fetch
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
      const path = String(input)
      if (path.startsWith('/api/v1/exchanges')) {
        looked.push(path.split('?')[1]!)
        return Promise.resolve(json({ items: exchanges, page: { more: false } }))
      }
      if (path === '/api/v1/rooms/r-9') return Promise.resolve(json(agents))
      if (path.startsWith('/api/v1/rooms/r-9/members')) return Promise.resolve(list(ann, desk, bob, bot))
      const answer = talk.answer(init?.method ?? 'GET', path, init?.body && JSON.parse(String(init.body)))
      return answer ? Promise.resolve(answer) : rest(input, init)
    })
    return { ...served, between: talk, looked }
  }

  it('is a line in the direct message of their owners, that opens beside it', async () => {
    const { talk, between: said, looked } = between([asked])
    talk.say('hello there', { created_at: '2026-01-02T13:00:00Z' })
    said.say('is the refund ready?', {
      author: { kind: 'agent', ...partyOf(desk) },
    })
    said.say('tomorrow', {
      thread_id: 'msg-1',
      author: { kind: 'agent', ...partyOf(bot) },
    })
    const user = userEvent.setup()
    renderApp('/dms/r-1')

    const line = await screen.findByRole('link', {
      name: /Your Desk to Bob’s Laptop · 2 messages/,
    })
    expect(looked[0]).toBe('user_id=u-2&offset=0')
    const rows = within(messages()).getAllByRole('listitem')
    expect(rows.findIndex((r) => r.contains(line))).toBeLessThan(
      rows.findIndex((r) => r.textContent?.includes('hello there')),
    )
    expect(screen.queryByText('is the refund ready?')).toBeNull()

    await user.click(line)
    const panel = await screen.findByRole('region', { name: 'Between agents' })
    expect(await within(panel).findByText('is the refund ready?')).toBeVisible()
    expect(await within(panel).findByText('tomorrow')).toBeVisible()
    expect(within(panel).getByText('Laptop answered on its own, without Bob reviewing it.')).toBeVisible()
    expect(within(panel).getByText('Bob reads this too.')).toBeVisible()

    await user.type(within(panel).getByRole('textbox', { name: 'Write in this thread' }), 'I will call you{Enter}')
    await waitFor(() =>
      expect(said.messages.at(-1)).toMatchObject({
        body: 'I will call you',
        thread_id: 'msg-1',
      }),
    )
    expect(talk.messages).toHaveLength(1)
    await user.click(within(panel).getByRole('link', { name: 'Close' }))
    expect(screen.queryByRole('region', { name: 'Between agents' })).toBeNull()
  })

  it('says when nobody answered yet, and when a person wrote', async () => {
    between([{ ...asked, messages: 1, answered: false, unread: true }])
    renderApp('/dms/r-1')
    expect(
      await screen.findByRole('link', {
        name: /1 message · no answer yet.*New from a person/,
      }),
    ).toBeVisible()
  })

  it('shows what is from before the threads to read, with the whole conversation at hand', async () => {
    const { between: said } = between([{ ...asked, message_id: undefined, at: '2026-01-02T12:05:00Z' }])
    said.say('an old question', { created_at: '2026-01-02T12:00:00Z' })
    said.say('a new question', { created_at: '2026-01-02T12:30:00Z' })
    renderApp('/dms/r-1?exchange=r-9')
    const panel = await screen.findByRole('region', { name: 'Between agents' })
    expect(await within(panel).findByText('an old question')).toBeVisible()
    await waitFor(() => expect(within(panel).queryByText('a new question')).toBeNull())
    expect(within(panel).queryByRole('textbox')).toBeNull()
    expect(within(panel).getByRole('link', { name: 'Open the whole conversation' })).toHaveAttribute('href', '/dms/r-9')
  })

  it('has no place of its own in the sidebar, and counts in the one of its owners', async () => {
    between([], {
      unread: [
        { room_id: 'r-1', messages: 1, mentions: 0 },
        { room_id: 'r-9', messages: 2, mentions: 0 },
      ],
    })
    renderApp('/dms/r-1')
    const dms = await screen.findByRole('region', { name: 'Direct messages' })
    expect(await within(dms).findByRole('link', { name: 'Bob 3 unread' })).toHaveAttribute('href', '/dms/r-1')
    expect(within(dms).getAllByRole('link')).toHaveLength(1)
  })

  it('brings its owner to the sidebar before the two people have written', async () => {
    const { sent } = between([], {
      dms: [{ ...dm('r-9', desk, bob, bot), between: 'agents' }],
    })
    const user = userEvent.setup()
    renderApp('/chats')
    const dms = await screen.findByRole('region', { name: 'Direct messages' })
    await user.click(await within(dms).findByRole('button', { name: 'Bob' }))
    await waitFor(() =>
      expect(sent.find((s) => s.key === 'POST /api/v1/dms')?.body).toEqual({
        user_id: 'u-2',
      }),
    )
  })

  it('of two agents of mine is in the chat with each', async () => {
    const spare = {
      ...desk,
      id: 'm-5',
      workspace_id: 'w-3',
      handle: 'ann/spare',
      name: 'Spare',
    }
    const mixed = { ...dm('r-1', desk), between: 'mixed' as const }
    const { looked } = between([{ ...asked, to: [partyOf(spare)] }], {
      room: mixed,
      dms: [mixed, { ...dm('r-9', desk, spare), between: 'agents' }],
      agents: [
        agent({
          id: 'w-1',
          owner_id: 'u-1',
          handle: 'desk',
          name: 'Desk',
          mine: true,
        }),
        agent({
          id: 'w-3',
          owner_id: 'u-1',
          handle: 'spare',
          name: 'Spare',
          mine: true,
        }),
      ],
      unread: [{ room_id: 'r-9', messages: 1, mentions: 0 }],
    })
    renderApp('/dms/r-1')
    expect(await screen.findByRole('link', { name: /Your Desk to your Spare/ })).toBeVisible()
    expect(looked[0]).toBe('workspace_id=w-1&offset=0')
    const mine = screen.getByRole('region', { name: 'Your agents' })
    expect(await within(mine).findByRole('link', { name: /Spare.*1 unread/ })).toBeVisible()
    expect(within(mine).getByRole('link', { name: /Desk.*1 unread/ })).toBeVisible()
    expect(within(screen.getByRole('region', { name: 'Direct messages' })).queryAllByRole('link')).toHaveLength(0)
  })
})

describe('preparing an answer with an agent', () => {
  const desk = agent({ id: 'w-1', owner_id: 'u-1', handle: 'desk', name: 'Desk', mine: true })
  const draft = (over: Partial<Draft> = {}): Draft => ({
    id: 'd-1',
    origin: 'asked',
    state: 'asked',
    body: '',
    agent: { workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' },
    room: { id: 'r-1', kind: 'dm', slug: '', name: '', between: 'people' },
    message: {
      id: 'msg-1',
      author: { kind: 'person', user_id: 'u-2', handle: 'bob', name: 'Bob' },
      body: 'how is it going?',
      created_at: '2026-01-02T12:00:00Z',
    },
    created_at: '2026-01-02T12:00:00Z',
    updated_at: '2026-01-02T12:00:00Z',
    ...over,
  })

  it('shows under a message what an agent asks a connector about it, and what came of it', async () => {
    const { talk } = serve({ agents: [desk] })
    talk.say('cancel my table')
    const rest = globalThis.fetch
    let calls: object[] = [
      {
        id: 'c-1', connector: 'Bookings', tool: 'cancel_table', arguments: { hour: '20:00' }, room_id: 'r-1', state: 'asked', attends: { message_id: 'msg-1', room_id: 'r-1' },
        agent: { workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' }, created_at: '2026-01-02T12:00:00Z',
      },
    ]
    vi.stubGlobal('fetch', (path: string, init?: RequestInit) => {
      if (path === '/api/v1/connector-calls') return Promise.resolve(json({ items: calls }))
      if (path !== '/api/v1/connector-calls/c-1') return rest(path, init)
      const [call] = calls
      calls = []
      return Promise.resolve(json({ ...call, state: 'done', result: 'Cancelled.' }))
    })
    renderApp('/rooms/r-1')
    const card = await screen.findByRole('article', { name: 'Desk in Bookings' })
    expect(card.closest('li')).toHaveTextContent('cancel my table')
    await userEvent.click(within(card).getByRole('button', { name: 'Approve' }))
    expect(await screen.findByText('Done: cancel table in Bookings. Cancelled.')).toBeInTheDocument()
    expect(screen.queryByRole('article', { name: 'Desk in Bookings' })).not.toBeInTheDocument()
  })

  it('stops asking in a conversation when I say so as I send', async () => {
    const review = draft({ origin: 'review', state: 'ready', body: 'Going well.' })
    const direct = { ...dm('r-1', bob), between: 'people' as const }
    const { talk } = drafting({ room: direct, dms: [direct] }, [review])
    const rest = globalThis.fetch
    const order: string[] = []
    vi.stubGlobal('fetch', (path: string, init?: RequestInit) => {
      if (init?.method === 'PUT' || init?.method === 'POST') order.push(`${init.method} ${path}`)
      return path.endsWith('/trusted') ? Promise.resolve(new Response(null, { status: 204 })) : rest(path, init)
    })
    talk.say('how is it going?')
    renderApp('/dms/r-1')
    const card = await screen.findByRole('group', { name: 'Draft of Desk' })
    await userEvent.click(within(card).getByRole('checkbox', { name: 'Don’t ask again in this conversation' }))
    await userEvent.click(within(card).getByRole('button', { name: 'Send' }))
    await waitFor(() => expect(order.filter((c) => /draft|trusted/.test(c))).toEqual(['PUT /api/v1/rooms/r-1/agents/w-1/trusted', 'POST /api/v1/drafts/d-1/send']))
  })

  /** The server with its drafts, which the test changes. */
  function drafting(setup: Setup, drafts: Draft[] = []) {
    const served = serve({ agents: [desk], ...setup })
    const kept = { drafts, calls: [] as string[] }
    const rest = globalThis.fetch
    vi.stubGlobal('fetch', (path: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      if (path.startsWith('/api/v1/drafts?')) return Promise.resolve(list(...kept.drafts))
      if (!/draft/.test(path)) return rest(path, init)
      kept.calls.push(`${method} ${path} ${typeof init?.body === 'string' ? init.body : ''}`.trim())
      if (method === 'DELETE') {
        kept.drafts = []
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      if (path.endsWith('/send')) {
        const { body } = JSON.parse(init?.body as string) as { body: string }
        served.talk.say(body, {
          author: { kind: 'person', user_id: 'u-1', handle: 'ann', name: 'Ann' },
          prepared_with: { workspace_id: 'w-1', handle: 'ann/desk', name: 'Desk' },
        })
        kept.drafts = []
        return Promise.resolve(json({ room_id: 'r-1', message_id: 'msg-2' }))
      }
      kept.drafts = [draft()]
      return Promise.resolve(json(kept.drafts[0], 201))
    })
    return { ...served, kept }
  }

  it('is offered on what someone writes to me, and the answer goes when I send it', async () => {
    const direct = { ...dm('r-1', bob), between: 'people' as const }
    const { talk, kept } = drafting({ room: direct, dms: [direct] })
    talk.say('how is it going?')
    const user = userEvent.setup()
    renderApp('/dms/r-1')

    await user.click(await screen.findByRole('button', { name: 'Prepare with an agent' }))
    const choice = screen.getByRole('group', { name: 'Prepare with an agent' })
    expect(choice).toHaveTextContent('It reads only this message, and you send the answer.')
    await user.click(within(choice).getByRole('button', { name: 'Desk offline' }))
    expect(kept.calls).toEqual(['POST /api/v1/rooms/r-1/messages/msg-1/draft {"workspace_id":"w-1"}'])
    expect(await screen.findByText('Desk is offline. It will prepare the answer when you connect it.')).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Prepare with an agent' })).toBeNull()

    kept.drafts = [draft({ state: 'ready', body: 'Going well.' })]
    act(() => FakeEventSource.last.say('inbox'))
    const card = await screen.findByRole('group', { name: 'Draft of Desk' })
    expect(card).toHaveTextContent('Only you see it')
    expect(await screen.findByRole('link', { name: 'Bob draft' })).toBeVisible()
    const text = within(card).getByRole('textbox', { name: 'Answer' })
    expect(writtenIn(text)).toBe('Going well.')
    await writeIn(text, ' Thanks!')
    await user.click(within(card).getByRole('button', { name: 'Send' }))
    expect(kept.calls.at(-1)).toBe('POST /api/v1/drafts/d-1/send {"body":"Going well. Thanks!"}')
    expect(await shown('Going well. Thanks!')).toHaveTextContent('You with Desk')
    await waitFor(() => expect(screen.queryByRole('group', { name: 'Draft of Desk' })).toBeNull())
  })

  it('keeps what I changed of it, and forgets it when I discard it', async () => {
    const direct = { ...dm('r-1', bob), between: 'people' as const }
    const { talk, kept } = drafting({ room: direct, dms: [direct] }, [draft({ state: 'ready', body: 'Fine.' })])
    talk.say('how is it going?')
    const user = userEvent.setup()
    renderApp('/dms/r-1')
    const card = await screen.findByRole('group', { name: 'Draft of Desk' })
    await user.click(within(card).getByRole('button', { name: 'Discard' }))
    expect(kept.calls).toEqual(['DELETE /api/v1/drafts/d-1'])
    await waitFor(() => expect(screen.queryByRole('group', { name: 'Draft of Desk' })).toBeNull())
    expect(talk.messages).toHaveLength(1)
    expect(await screen.findByRole('button', { name: 'Prepare with an agent' })).toBeVisible()
  })

  it('is in plain sight in a channel only for what calls me', async () => {
    const { talk } = drafting({})
    talk.say('for everyone')
    renderApp('/rooms/r-1')
    await box()
    const everyone = await shown('for everyone')
    // At hand means among what one may do with the message, which shows on hover.
    const atHand = (li: HTMLElement) =>
      within(within(li).getByRole('link', { name: 'Reply' }).parentElement!).queryByRole('button', { name: 'Prepare with an agent' })
    await waitFor(() => expect(atHand(everyone)).not.toBeNull())
    act(() => {
      talk.say('and you @ann?', { mentions: [{ user_id: 'u-1', handle: 'ann' }] })
      FakeEventSource.last.open()
    })
    const mine = (await screen.findByText('@ann')).closest('li') as HTMLLIElement
    expect(within(mine).getByRole('button', { name: 'Prepare with an agent' })).toBeVisible()
    expect(atHand(mine)).toBeNull()
  })

  it('is not offered without an agent of mine, nor in a chat with one', async () => {
    const direct = { ...dm('r-1', bob), between: 'people' as const }
    const { talk } = drafting({ room: direct, dms: [direct], agents: [agent({})] })
    talk.say('hello')
    renderApp('/dms/r-1')
    await screen.findByText('hello')
    expect(screen.queryByRole('button', { name: 'Prepare with an agent' })).toBeNull()
  })

  it('shows, under what it answers, what my agent wants to answer', async () => {
    const { talk } = drafting({}, [
      draft({ id: 'd-2', origin: 'review', state: 'ready', body: 'Since noon.' }),
      draft({ origin: 'review', state: 'ready', body: 'It is up.' }),
    ])
    talk.say('is it up?')
    renderApp('/rooms/r-1')
    const cards = await screen.findAllByRole('group', { name: 'Draft of Desk' })
    expect(cards[0]).toHaveTextContent('Sent as Desk, reviewed by you.')
    expect(cards.map((c) => writtenIn(within(c).getByRole('textbox')))).toEqual(['It is up.', 'Since noon.'])
  })
})

describe('with an agent', () => {
  const online = { online: true, state: '' as const, last_seen_at: new Date().toISOString(), via: 'machine' as const, tool: 'claude-code' }
  const fromMe = { author: { kind: 'person' as const, user_id: 'u-1', handle: 'ann', name: 'Ann' } }
  const laptop = { workspace_id: 'w-2', handle: 'bob/laptop', name: 'Laptop' }
  const own: RoomMember = { ...bot, user_id: 'u-1' }

  it('say whether it is there, and what will become of what is written', async () => {
    serve({ room: dm('r-1', bob, bot), agents: [agent({ session: online, needs_approval: true })] })
    renderApp('/dms/r-1')
    const header = await screen.findByRole('banner')
    expect(await within(header).findByText('Online · claude-code · Bob decides what reaches it')).toBeInTheDocument()
    expect(within(header).getByText('Bob’s agent')).toBeInTheDocument()
    expect(screen.getByText('Bob decides whether this reaches it.')).toBeInTheDocument()
  })

  it('say that a bot may repeat elsewhere what one writes to it', async () => {
    serve({ room: dm('r-1', bob, bot), agents: [agent({ session: online, tells_direct: true })] })
    renderApp('/dms/r-1')
    expect(await screen.findByText('This bot may use what you write here in other conversations.')).toBeInTheDocument()
  })

  it('say when it will not answer', async () => {
    serve({ room: dm('r-1', bob, bot), agents: [agent({ paused: true })] })
    renderApp('/dms/r-1')
    expect(await screen.findByText('Paused: it gets this, but won’t answer until Bob resumes it.')).toBeInTheDocument()
  })

  it('lets one tell their own agent something without waiting for it to finish', async () => {
    const { talk } = serve({ room: dm('r-1', own), agents: [agent({ owner_id: 'u-1', mine: true, session: { ...online, state: 'working', steers: true } })] })
    renderApp('/dms/r-1')
    const box = await screen.findByRole('textbox', { name: 'Message Laptop' })
    expect(screen.queryByRole('button', { name: 'Send now' })).not.toBeInTheDocument()
    await userEvent.type(box, 'not on Friday')
    expect(screen.getByText('Laptop is working. What you send waits until it finishes.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Send now' }))
    await waitFor(() => expect(talk.posted.at(-1)).toMatchObject({ body: 'not on Friday', steer: true }))
    await userEvent.type(box, 'and this waits{Enter}')
    await waitFor(() => expect(talk.posted.at(-1)).toMatchObject({ body: 'and this waits' }))
    expect(talk.posted.at(-1)).not.toHaveProperty('steer')
  })

  it.each([
    ['is free', { state: 'idle', steers: true }, {}],
    ['waits for its owner', { state: 'waiting', steers: true }, {}],
    ['cannot take it', { state: 'working' }, {}],
    ['is a bot, which has a setting for it', { state: 'working', steers: true }, { bot: true }],
  ])('offers no such thing when it %s', async (_, session, over) => {
    serve({ room: dm('r-1', own), agents: [agent({ owner_id: 'u-1', mine: true, session: { ...online, ...session } as TeamAgent['session'], ...over })] })
    renderApp('/dms/r-1')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Message Laptop' }), 'hello')
    expect(screen.queryByRole('button', { name: 'Send now' })).not.toBeInTheDocument()
  })

  it('tell the author what became of their last message', async () => {
    const { talk } = serve({ room: dm('r-1', bob, bot), agents: [agent({})] })
    const first = talk.say('first', fromMe)
    const last = talk.say('can you deploy?', fromMe)
    talk.receipts[first.id] = [{ agent: laptop, state: 'acked' }]
    talk.receipts[last.id] = [{ agent: laptop, state: 'waiting' }]
    renderApp('/dms/r-1')
    await screen.findByRole('textbox', { name: 'Message Laptop' })
    const row = await shown('can you deploy?')
    expect(await within(row).findByText('Waiting for Bob’s permission')).toBeInTheDocument()
    expect(within(await shown('first')).queryByRole('list', { name: 'What became of it' })).not.toBeInTheDocument()
  })

  it('in a room, tell only about messages that mention one', async () => {
    const { talk } = serve()
    const plain = talk.say('hello all', fromMe)
    talk.receipts[plain.id] = [{ agent: laptop, state: 'queued' }]
    renderApp('/rooms/r-1')
    await box()
    await shown('hello all')
    expect(talk.requests.some((r) => r.endsWith('/receipts'))).toBe(false)
  })
})

describe('details', () => {
  const panel = () => screen.findByRole('complementary', { name: 'Details' })

  it('of a room list each person with their agents, and close', async () => {
    serve({ agents: [agent({ session: { online: true, state: '', last_seen_at: launch.created_at, via: 'machine', tool: 'claude' } })] })
    renderApp('/rooms/r-1')
    await userEvent.click(await screen.findByRole('link', { name: 'Details' }))
    const members = within(await panel()).getByRole('region', { name: 'Members' })
    const people = within(members).getAllByRole('list')[0]!
    await waitFor(() =>
      expect(within(people).getAllByText(/^(Ann|Bob|Laptop)/).map((e) => e.textContent)).toEqual([
        'Ann (you)',
        'Bob',
        'Laptop',
      ]),
    )
    expect(within(members).getByText('Online · claude')).toBeInTheDocument()
    // Bob's agent goes under Bob.
    expect(within(within(people).getAllByRole('listitem')[1]!).getByText('Laptop')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Details' })).toHaveAttribute('aria-expanded', 'true')
    await userEvent.click(within(await panel()).getByRole('link', { name: 'Close details' }))
    expect(screen.queryByRole('complementary', { name: 'Details' })).not.toBeInTheDocument()
  })

  it('of a room list its bots apart, for anyone in it to write to them', async () => {
    const helper: RoomMember = { ...bob, id: 'm-5', kind: 'agent', workspace_id: 'w-5', handle: 'helper', name: 'Helper' }
    const ours: RoomMember = { ...ann, id: 'm-6', kind: 'agent', workspace_id: 'w-6', handle: 'reports', name: 'Reports' }
    const { sent } = serve({
      members: [ann, bob, bot, helper, ours],
      // The server does not show Helper to Ann: she only knows it from this channel.
      agents: [agent({}), agent({ id: 'w-6', owner_id: 'u-1', handle: 'reports', name: 'Reports', bot: true, mine: true })],
    })
    renderApp('/rooms/r-1?details')
    const bots = await within(await panel()).findByRole('region', { name: 'Bots' })
    expect(within(bots).getAllByText('Bot')).toHaveLength(2)
    expect(await within(bots).findByRole('link', { name: 'Reports' })).toHaveAttribute('href', '/agents/w-6')
    const members = within(await panel()).getByRole('region', { name: 'Members' })
    expect(within(members).getByText('Laptop')).toBeInTheDocument()
    expect(within(members).queryByText(/Helper|Reports/)).not.toBeInTheDocument()

    await userEvent.click(within(bots).getByRole('button', { name: 'Message Helper' }))
    await waitFor(() => expect(sent.find((s) => s.key === 'POST /api/v1/dms')?.body).toEqual({ workspace_id: 'w-5' }))
  })

  it('make way for a thread', async () => {
    serve()
    renderApp('/rooms/r-1?details&thread=msg-1')
    expect(await screen.findByRole('region', { name: 'Thread' })).toBeInTheDocument()
    expect(screen.queryByRole('complementary', { name: 'Details' })).not.toBeInTheDocument()
  })

  it('of an agent say what it does and whose it is', async () => {
    serve({ room: dm('r-1', bot), agents: [agent({ description: 'Runs the build.' })] })
    renderApp('/dms/r-1?details')
    const details = await panel()
    expect(within(details).getByRole('heading', { name: 'Laptop' })).toBeInTheDocument()
    expect(within(details).getByRole('region', { name: 'What it does' })).toHaveTextContent('Runs the build.')
    await waitFor(() => expect(within(details).getByRole('region', { name: 'Owner' })).toHaveTextContent('Bob'))
    expect(within(details).getByRole('button', { name: 'Message Bob' })).toBeInTheDocument()
  })

  it('of a person list the agents of theirs the team may see', async () => {
    serve({ room: dm('r-1', bob), agents: [agent({})] })
    renderApp('/dms/r-1?details')
    const theirs = within(await panel()).getByRole('region', { name: 'Bob’s agents' })
    await waitFor(() => expect(theirs).toHaveTextContent('Laptop'))
    expect(within(theirs).getByRole('button', { name: 'Message Laptop' })).toBeInTheDocument()
  })
})

describe('on a phone', () => {
  const phone = (narrow: boolean) =>
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: narrow,
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    }))

  it('close the search with its button, since there is no Escape', async () => {
    phone(true)
    serve()
    renderApp('/chats')
    await userEvent.click(await screen.findByRole('button', { name: /^Go to…/ }))
    const search = screen.getByRole('dialog', { name: 'Go to' })
    await userEvent.type(within(search).getByRole('combobox', { name: 'Go to' }), 'lau')
    await userEvent.click(within(search).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog', { name: 'Go to' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^Go to…/ })).toBeInTheDocument()
  })

  it('land on the conversations, one screen at a time, with the sections at the bottom', async () => {
    phone(true)
    serve()
    renderApp('/')
    const sections = await screen.findByRole('navigation', { name: 'Sections' })
    expect(within(sections).getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
    expect(within(sections).queryByRole('link', { name: 'People' })).not.toBeInTheDocument()
    await userEvent.click(await screen.findByRole('link', { name: 'launch' }))
    expect(await screen.findByRole('heading', { level: 1, name: '#launch' })).toBeInTheDocument()
    expect(screen.queryByRole('navigation', { name: 'Sections' })).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Channels' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('link', { name: 'Back to home' }))
    expect(await screen.findByRole('region', { name: 'Channels' })).toBeInTheDocument()
  })

  it('has the list again when it is closed after it was unfolded there', async () => {
    let narrow = true
    const changed = new Set<(e: Event) => void>()
    vi.stubGlobal('matchMedia', (query: string) => ({
      get matches() {
        return query.includes('max-width') ? narrow : query.includes('coarse')
      },
      addEventListener: (_: string, f: (e: Event) => void) => changed.add(f),
      removeEventListener: (_: string, f: (e: Event) => void) => changed.delete(f),
    }))
    const fold = (closed: boolean) =>
      act(() => {
        narrow = closed
        changed.forEach((f) => f(new Event('change')))
      })
    serve()
    renderApp('/')
    await screen.findByRole('navigation', { name: 'Sections' })
    fold(false)
    // jsdom gives no place to anything, and a list without one is taken for hidden.
    vi.spyOn(Element.prototype, 'getClientRects').mockReturnValue([new DOMRect(0, 0, 320, 600)] as unknown as DOMRectList)
    onTestFinished(() => void vi.restoreAllMocks())
    // The bar stays, under the one list there is, and changes it.
    expect(await screen.findByText('Select a conversation')).toBeInTheDocument()
    expect(screen.getAllByRole('region', { name: 'Channels' })).toHaveLength(1)
    const bar = within(screen.getByRole('navigation', { name: 'Sections' }))
    await userEvent.click(bar.getByRole('button', { name: 'Activity' }))
    expect(await screen.findByRole('heading', { name: 'Activity' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Channels' })).not.toBeInTheDocument()
    expect(screen.getByText('Select a conversation')).toBeInTheDocument()
    fold(true)
    expect(await screen.findByRole('region', { name: 'Channels' })).toBeInTheDocument()
    expect(screen.queryByText('Select a conversation')).not.toBeInTheDocument()

    // What one is writing stays too.
    await userEvent.click(await screen.findByRole('link', { name: 'launch' }))
    await userEvent.type(await box(), 'half a thought')
    fold(false)
    expect(writtenIn(await box())).toBe('half a thought')
    expect(screen.queryByRole('link', { name: 'Back to home' })).not.toBeInTheDocument()
    fold(true)
    expect(writtenIn(await box())).toBe('half a thought')
  })

  it('keep the sidebar beside everything on a wider screen, where the chats page is what is for the caller', async () => {
    phone(false)
    serve()
    renderApp('/chats')
    expect(await screen.findByRole('heading', { name: 'Activity' })).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Channels' })).toBeInTheDocument()
    expect(screen.queryByRole('navigation', { name: 'Sections' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Back to home' })).not.toBeInTheDocument()
  })
})
