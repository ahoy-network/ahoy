import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { BotRun, BotSetup, DeclaredSetting, Workspace } from '@/lib/api'
import { choose, json, makeMe, mockFetch, renderApp } from '@/test/utils'

const ADMIN = ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:team:read', 'ahoy:admin:access']
const bot = {
  id: 'w-1',
  owner_id: 'u-1',
  handle: 'browser',
  name: 'Browser',
  description: '',
  visibility: 'team',
  wake_policy: 'anyone',
  paused: false,
  show_session: true,
  bot: true,
  review_answers: false,
  files: 'free',
  created_at: '2026-01-02T12:00:00Z',
  updated_at: '2026-01-02T12:00:00Z',
} satisfies Workspace
const setting = (s: Partial<DeclaredSetting> & Pick<DeclaredSetting, 'id' | 'name' | 'type'>): DeclaredSetting => ({ default: '', value: '', chosen: false, ...s })
const setup = (over: Partial<BotSetup> = {}): BotSetup => ({
  name: 'Browser',
  about: 'Reads the web',
  settings: [
    setting({
      id: 'prompt',
      name: 'Instructions',
      type: 'text',
      multiline: true,
      default: 'Be brief',
      value: 'Be long',
      chosen: true,
    }),
    setting({
      id: 'tone',
      name: 'Tone',
      type: 'select',
      options: [
        { value: 'a', name: 'Formal' },
        { value: 'b', name: 'Friendly' },
      ],
      default: 'a',
      value: 'a',
    }),
    setting({
      id: 'loud',
      name: 'Loud',
      type: 'boolean',
      default: 'false',
      value: 'false',
    }),
    setting({ id: 'key', name: 'Key', type: 'secret', required: true }),
  ],
  missing: ['key'],
  conversations: { value: 2, max: 4, chosen: false },
  environments: { value: 1, max: 1, chosen: false },
  while_working: 'steer',
  pages: [],
  updated_at: '2026-01-02T12:00:00Z',
  ...over,
})
const none = () => json({ error: { code: 'NOT_FOUND', message: 'bot package not found' } }, 404)
const up = (received: number, more = {}) => json({ id: 'p-1', received, ready: false, part_bytes: 4, ...more })
const zip = new File(['abcdef'], 'browser.zip', { type: 'application/zip' })

const bodies = (fetch: ReturnType<typeof mockFetch>['fetch'], method: string) =>
  fetch.mock.calls.filter(([, init]) => init?.method === method).map(([, init]) => JSON.parse(init!.body as string) as unknown)

describe('a bot', () => {
  describe('when someone writes while it works', () => {
    const online = { online: true, state: 'idle', last_seen_at: '2026-01-02T12:00:00Z', via: 'key', tool: 'x' }
    const seen = (session: object) => ({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': json(setup()),
      'GET /api/v1/team/agents?limit=200&offset=0': json({ items: [{ ...bot, mine: true, needs_approval: false, session }], page: { total: 1, limit: 200, offset: 0 } }),
      'PATCH /api/v1/workspaces/w-1/setup': json(setup({ while_working: 'queue' })),
    })

    it('reads it right away, or finishes first', async () => {
      const { fetch } = mockFetch(seen({ ...online, steers: true }))
      renderApp('/agents/w-1/settings')
      const choose = await screen.findByLabelText('If someone writes while it works')
      expect(choose).toHaveTextContent('Reads it right away')
      await userEvent.click(choose)
      await userEvent.click(await screen.findByRole('option', { name: /Finishes first/ }))
      await waitFor(() => expect(choose).toHaveTextContent('Finishes first'))
      expect(bodies(fetch, 'PATCH')).toEqual([{ while_working: 'queue' }])
    })

    it('looks before it answers when its program takes nothing meanwhile', async () => {
      mockFetch(seen({ ...online, steers: false }))
      renderApp('/agents/w-1/settings')
      expect(await screen.findByLabelText('If someone writes while it works')).toHaveTextContent('Reads it before it answers')
      expect(screen.getByText(/Its program cannot read messages while it works/)).toBeVisible()
    })

    it('only finishes first with an ahoy that does not know of this', async () => {
      mockFetch(seen(online))
      renderApp('/agents/w-1/settings')
      expect(await screen.findByText(/its image needs a newer version of ahoy/)).toBeVisible()
      expect(screen.queryByLabelText('If someone writes while it works')).toBeNull()
    })
  })

  it('stays where it is spoken to, unless one opens it', async () => {
    let reach: Partial<Workspace> = { reads: 'here', writes: 'here', outside: 'thread' }
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'GET /api/v1/workspaces/w-1': () => json({ ...bot, ...reach }),
      'GET /api/v1/workspaces/w-1/setup': json(setup()),
      'PATCH /api/v1/workspaces/w-1': () => json({ ...bot, ...(reach = { ...reach, reads: 'all' }) }),
    })
    renderApp('/agents/w-1/settings')
    const reads = await screen.findByLabelText('What it can read')
    expect(reads).toHaveTextContent('Only where it is spoken to')
    expect(screen.getByLabelText('Where it can write')).toHaveTextContent('Only where it is spoken to')
    expect(screen.getByLabelText('When someone writes through a connector')).toHaveTextContent('Only that conversation')
    await userEvent.click(reads)
    await userEvent.click(await screen.findByRole('option', { name: /Also its direct messages/ }))
    await waitFor(() => expect(reads).toHaveTextContent('Also its direct messages'))
    expect(screen.getByText(/It could tell one person what another wrote to it in private/)).toBeVisible()
    expect(bodies(fetch, 'PATCH')).toEqual([{ reads: 'all' }])
  })

  it('is made from its zip', async () => {
    const { calls, fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'POST /api/v1/bots/packages': up(0),
      'PUT /api/v1/bots/packages/p-1/content?offset=0': up(4),
      'PUT /api/v1/bots/packages/p-1/content?offset=4': up(6, {
        ready: true,
        name: 'Browser',
        about: 'Reads the web',
      }),
      'POST /api/v1/admin/bots': json(bot, 201),
      'PUT /api/v1/workspaces/w-1/package': json(setup()),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': json(setup()),
    })
    renderApp('/admin/bots/new')
    await userEvent.upload(await screen.findByLabelText('Choose a zip: file'), zip)
    const form = await screen.findByRole('form', { name: 'Bot' })
    expect(within(form).getByLabelText('Name')).toHaveValue('Browser')
    await userEvent.click(screen.getByRole('button', { name: 'Create bot' }))
    await screen.findByRole('form', { name: 'Configuration' })
    expect(bodies(fetch, 'POST')).toEqual([
      { size: 6 },
      {
        handle: 'browser',
        name: 'Browser',
        description: 'Reads the web',
        visibility: 'team',
      },
    ])
    expect(calls).toContain('PUT /api/v1/workspaces/w-1/package')
  })

  it('is given a machine when there are several', async () => {
    const machine = { state: 'online', hint: 'ab12', memory_mb: 2048, cpus: 2, created_at: '2026-01-02T12:00:00Z' }
    const { calls, fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'GET /api/v1/bots/runners': json([
        { ...machine, id: 'm-1', name: 'Cellar' },
        { ...machine, id: 'm-2', name: 'Attic' },
      ]),
      'POST /api/v1/bots/packages': up(6, { ready: true, name: 'Browser' }),
      'POST /api/v1/admin/bots': json(bot, 201),
      'PUT /api/v1/workspaces/w-1/package': json(setup()),
      'PUT /api/v1/bots/runs/w-1/runner': new Response(null, { status: 204 }),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': json(setup()),
    })
    renderApp('/admin/bots/new')
    await userEvent.upload(await screen.findByLabelText('Choose a zip: file'), zip)
    const create = screen.getByRole('button', { name: 'Create bot' })
    const choose = await screen.findByLabelText('Machine')
    expect(create).toBeDisabled()
    await userEvent.click(choose)
    await userEvent.click(await screen.findByRole('option', { name: /Attic/ }))
    await userEvent.click(create)
    await screen.findByRole('form', { name: 'Configuration' })
    expect(bodies(fetch, 'PUT')).toEqual([{ package_id: 'p-1' }, { runner_id: 'm-2' }])
    expect(calls.indexOf('PUT /api/v1/workspaces/w-1/package')).toBeLessThan(calls.indexOf('PUT /api/v1/bots/runs/w-1/runner'))
  })

  it('says that there is no machine for it before it is made, and adds the first one there', async () => {
    let machines: object[] = []
    const attic = { id: 'm-1', name: 'Attic', state: 'silent', hint: 'ab12', created_at: '2026-01-02T12:00:00Z' }
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'GET /api/v1/bots/runners': () => json(machines),
      'POST /api/v1/bots/runners': () => {
        machines = [attic]
        return json({ ...attic, secret: 'ahr_new' }, 201)
      },
      'POST /api/v1/bots/packages': up(6, { ready: true, name: 'Browser' }),
    })
    renderApp('/admin/bots/new')
    await userEvent.upload(await screen.findByLabelText('Choose a zip: file'), zip)
    const adding = await screen.findByRole('form', { name: 'Add a machine' })
    expect(adding).toHaveTextContent('This server has no machine to run it')
    expect(screen.getByRole('button', { name: 'Create bot' })).toBeEnabled()
    await userEvent.type(within(adding).getByLabelText('Name of the machine'), 'Attic')
    await userEvent.click(within(adding).getByRole('button', { name: 'Add machine' }))
    expect(await screen.findByText('Runs on Attic')).toBeInTheDocument()
    expect(screen.getByText(/AHOY_RUNNER_KEY=ahr_new/)).toBeInTheDocument()
    expect(screen.getByLabelText('Name')).toHaveValue('Browser')
    expect(bodies(fetch, 'POST')).toEqual([{ size: 6 }, { name: 'Attic' }])
  })

  it('may be made without a zip, to run it somewhere else', async () => {
    const { calls, fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'POST /api/v1/admin/bots': json(bot, 201),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': none,
    })
    renderApp('/admin/bots/new')
    await userEvent.click(await screen.findByRole('button', { name: 'Create without a zip' }))
    await userEvent.type(await screen.findByLabelText('Name'), 'Browser')
    await userEvent.click(screen.getByRole('button', { name: 'Create bot' }))
    await screen.findByRole('heading', { name: 'Answers' })
    expect(await screen.findByText(/^Outside Ahoy/)).toBeInTheDocument()
    expect(bodies(fetch, 'POST')).toEqual([{ handle: 'browser', name: 'Browser', description: '', visibility: 'team' }])
    expect(calls).not.toContain('PUT /api/v1/workspaces/w-1/package')
  })

  it('says what is wrong with its zip', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'POST /api/v1/bots/packages': up(0, { part_bytes: 10 }),
      'PUT /api/v1/bots/packages/p-1/content?offset=0': json(
        {
          error: {
            code: 'VALIDATION',
            message: 'the package needs a Dockerfile in its folder',
          },
        },
        400,
      ),
    })
    renderApp('/admin/bots/new')
    await userEvent.upload(await screen.findByLabelText('Choose a zip: file'), zip)
    expect(await screen.findByRole('alert')).toHaveTextContent('needs a Dockerfile')
    expect(screen.queryByRole('form', { name: 'Bot' })).not.toBeInTheDocument()
  })

  it('is only uploaded by an administrator', async () => {
    mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN.slice(0, -1) })),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': none,
    })
    renderApp('/agents/w-1/settings')
    await screen.findByRole('heading', { name: 'Answers' })
    await waitFor(() => expect(screen.queryByText('Upload a zip')).not.toBeInTheDocument())
    expect(screen.queryByRole('heading', { name: 'Configuration' })).not.toBeInTheDocument()
  })

  it('is configured with what its package declares', async () => {
    const saved = setup({
      missing: [],
      settings: setup().settings.map((s) => (s.id === 'key' ? { ...s, chosen: true } : s)),
    })
    const { fetch } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN.slice(0, -1) })),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': json(setup()),
      'PATCH /api/v1/workspaces/w-1/setup': json(saved),
    })
    renderApp('/agents/w-1/settings')
    const form = await screen.findByRole('form', { name: 'Configuration' })
    const save = within(form).getByRole('button', { name: 'Save' })
    expect(save).toBeDisabled()
    expect(within(form).getByText('The bot needs this to work.')).toBeInTheDocument()
    expect(within(form).getByLabelText('Environments')).toBeDisabled()
    expect(screen.queryByText('Upload a new version')).not.toBeInTheDocument()

    await userEvent.click(
      within(form).getByRole('button', {
        name: 'Use the default: Instructions',
      }),
    )
    expect(within(form).getByLabelText('Instructions')).toHaveValue('Be brief')
    await choose(within(form).getByLabelText('Tone'), 'Friendly')
    await userEvent.click(within(form).getByRole('switch', { name: 'Loud' }))
    await userEvent.click(within(form).getByRole('switch', { name: 'Loud' })) // back as it was
    await userEvent.type(within(form).getByLabelText('Key'), 's3cret')
    const many = within(form).getByLabelText('Conversations at once')
    await userEvent.clear(many)
    await userEvent.type(many, '3')
    await userEvent.click(save)

    await within(form).findByText('Saved. It is not shown again.')
    expect(bodies(fetch, 'PATCH')).toEqual([{ values: { prompt: null, tone: 'b', key: 's3cret' }, conversations: 3 }])
    expect(within(form).getByLabelText('Key')).toHaveValue('')
    expect(save).toBeDisabled()
  })

  it('shows the bot.yaml it was uploaded with', async () => {
    const { calls } = mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN.slice(0, -1) })),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': json(setup()),
      'GET /api/v1/workspaces/w-1/setup/manifest': json({ text: '# mine\nversion: 1\nname: Browser\n' }),
    })
    renderApp('/agents/w-1/settings')
    const see = await screen.findByRole('button', { name: 'See bot.yaml' })
    expect(calls).not.toContain('GET /api/v1/workspaces/w-1/setup/manifest')
    await userEvent.click(see)
    const dialog = await screen.findByRole('dialog', { name: 'bot.yaml' })
    await waitFor(() => expect(dialog.querySelector('code')).toHaveTextContent('# mine version: 1 name: Browser'))
    expect(within(dialog).getByRole('button', { name: 'Copy code' })).toBeInTheDocument()
  })

  const run = (over: Partial<BotRun> = {}): BotRun => ({
    on: false,
    state: '',
    serving: false,
    up: 0,
    environments: 1,
    current: true,
    runner: 'online',
    missing: [],
    ...over,
  })
  const settings = (now: BotRun, more = {}) =>
    mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN.slice(0, -1) })),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/workspaces/w-1/setup': json(setup({ missing: now.missing })),
      'GET /api/v1/workspaces/w-1/run': json(now),
      ...more,
    })

  it('is turned on, restarted and turned off', async () => {
    const { fetch } = settings(run(), {
      'POST /api/v1/workspaces/w-1/run': json(run({ on: true, state: 'building' })),
    })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await screen.findByRole('switch', { name: 'On' }))
    expect(await screen.findByText(/The first time takes a few minutes/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Restart the bot' }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete its files' }))
    await userEvent.click(within(screen.getByRole('group', { name: /cannot be undone/ })).getByRole('button', { name: 'Delete its files' }))
    await userEvent.click(screen.getByRole('switch', { name: 'On' }))
    await waitFor(() => expect(bodies(fetch, 'POST')).toEqual([{ action: 'on' }, { action: 'restart' }, { action: 'wipe' }, { action: 'off' }]))
  })

  it('needs no key of its owner, who is told what revoking its own does', async () => {
    settings(run({ on: true, state: 'running' }), {
      'GET /api/v1/workspaces/w-1/keys?offset=0': json({
        items: [{ id: 'k-1', workspace_id: 'w-1', name: 'Bot runner', hint: 'ab12', created_at: '2026-01-02T12:00:00Z', last_used_at: null }],
        page: { total: 1, limit: 50, offset: 0 },
      }),
    })
    renderApp('/agents/w-1/settings')
    expect(await screen.findByText(/Ahoy gives this bot its own/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Manage its keys' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Revoke Bot runner' }))
    expect(screen.getByRole('group', { name: /stops answering until you restart it/ })).toBeInTheDocument()
  })

  it('is not turned on without what it needs', async () => {
    settings(run({ missing: ['key'] }))
    renderApp('/agents/w-1/settings')
    expect(await screen.findByRole('switch', { name: 'On' })).toBeDisabled()
    expect(screen.getByText(/Fill in the settings it needs/)).toBeInTheDocument()
  })

  it('says why it does not work, and shows its log', async () => {
    settings(
      run({
        on: true,
        state: 'failed',
        serving: true,
        detail: 'step 3: no such package',
      }),
      {
        'GET /api/v1/workspaces/w-1/run/log': json({
          text: 'hello from the bot',
        }),
      },
    )
    renderApp('/agents/w-1/settings')
    expect(await screen.findByText(/the one before goes on/)).toBeInTheDocument()
    expect(screen.getByText('step 3: no such package')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'See the log' }))
    expect(await screen.findByText('hello from the bot')).toBeInTheDocument()
  })

  const pages = [
    { id: 'chrome', name: 'Chrome', access: 'owner' as const, on: true, addresses: ['https://chrome-1-w.bots.test/vnc', 'https://chrome-2-w.bots.test/vnc'] },
    { id: 'links', name: 'Links', access: 'public' as const, on: false, addresses: ['https://links-1-w.bots.test/', 'https://links-2-w.bots.test/'] },
  ]

  it('opens a page of the bot with a pass that no address has', async () => {
    const { fetch } = settings(run({ on: true, state: 'running', serving: true }), {
      'GET /api/v1/workspaces/w-1/setup': json(setup({ missing: [], pages })),
      'POST /api/v1/workspaces/w-1/pages/chrome/2/open': json({ address: 'https://chrome-2-w.bots.test/.ahoy/enter', pass: 's3cret' }),
    })
    const tab = { close: vi.fn(), opener: window }
    const opened = vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    const sent: string[] = []
    vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(function (this: HTMLFormElement) {
      sent.push(this.method, this.action, this.target, String(new FormData(this).get('pass')))
    })
    renderApp('/agents/w-1/settings')
    await waitFor(async () => expect(await screen.findByRole('button', { name: 'Open Chrome, environment 2' })).toBeEnabled())
    await userEvent.click(screen.getByRole('button', { name: 'Open Chrome, environment 2' }))
    await waitFor(() => expect(sent).toEqual(['post', 'https://chrome-2-w.bots.test/.ahoy/enter', 'ahoy-page-w-1-chrome-2', 's3cret']))
    expect(opened).toHaveBeenCalledWith('', 'ahoy-page-w-1-chrome-2')
    expect(tab.opener).toBeNull()
    expect(fetch).toHaveBeenCalled()
  })

  it('asks before a page is open to the internet', async () => {
    const { fetch } = settings(run({ on: true, state: 'running', serving: true }), {
      'GET /api/v1/workspaces/w-1/setup': json(setup({ missing: [], pages })),
      'PATCH /api/v1/workspaces/w-1/setup': json(setup({ missing: [], pages: [pages[0]!, { ...pages[1]!, on: true }] })),
    })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await screen.findByRole('switch', { name: 'Links' }))
    expect(fetch.mock.calls.some(([, init]) => init?.method === 'PATCH')).toBe(false)
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Turn on' }))
    expect(await screen.findByRole('link', { name: 'https://links-1-w.bots.test/' })).toHaveAttribute('rel', expect.stringContaining('noopener'))
    const sent = fetch.mock.calls.find(([, init]) => init?.method === 'PATCH')
    expect(JSON.parse(String(sent?.[1]?.body))).toEqual({ published: { links: true } })
  })

  it('says that its machine does not answer', async () => {
    settings(run({ on: true, state: 'running', serving: true, runner: 'silent' }))
    renderApp('/agents/w-1/settings')
    expect(await screen.findByText(/does not answer/)).toBeInTheDocument()
  })
})
