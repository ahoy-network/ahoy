import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { BotTool, DeclaredSetting, KnownTool, ServerTool, Workspace } from '@/lib/api'
import { EXAMPLE } from '@/lib/tools'
import { FakeEventSource } from '@/test/eventSource'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const OWNER = ['ahoy:workspace:read', 'ahoy:workspace:write', 'ahoy:room:read', 'ahoy:team:read']
const ADMIN = [...OWNER, 'ahoy:admin:access']
const key: DeclaredSetting = { id: 'authorization', name: 'Key', hint: 'Make one in GitHub.', type: 'secret', required: true, default: '', value: '', chosen: false }
const github: KnownTool = { id: 'github', name: 'io.github/github', title: 'GitHub', about: 'Reads code.', host: 'api.github.test', asks: [key], sign_in: '', sign_in_at: '' }
const deepwiki: KnownTool = { id: 'deepwiki', name: 'com.deepwiki/deepwiki', title: 'DeepWiki', about: 'Answers questions.', host: 'mcp.deepwiki.test', asks: [], sign_in: '', sign_in_at: '' }
const notion: KnownTool = { id: 'notion', name: 'com.notion/mcp', title: 'Notion', about: 'Reads pages.', host: 'mcp.notion.test', asks: [], sign_in: 'open', sign_in_at: 'mcp.notion.test' }
const ours = (k: KnownTool, more: Partial<ServerTool> = {}): ServerTool => ({ ...k, id: `t-${k.id}`, reviewed: true, bots: [], added_at: '2026-01-02T12:00:00Z', app_id: '', redirect: '', ...more })
const items = (...all: unknown[]) => json({ items: all })
const list = (...all: unknown[]) => json({ items: all, page: { total: all.length, limit: 200, offset: 0 } })
const nothing = () => new Response(null, { status: 204 })
const refused = (message: string) => json({ error: { code: 'VALIDATION', message } }, 400)
const bodies = (fetch: ReturnType<typeof mockFetch>['fetch'], method: string) =>
  fetch.mock.calls.filter(([, init]) => init?.method === method).map(([, init]) => JSON.parse(init!.body as string) as unknown)

describe('the tools of the server', () => {
  const serve = (have: ServerTool[], more: Parameters<typeof mockFetch>[0] = {}) =>
    mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
      'GET /api/v1/admin/tools': items(...have),
      'GET /api/v1/catalog/tools': items(github, deepwiki),
      ...more,
    })

  it('says what each one is, and who has it', async () => {
    serve([ours(github, { bots: ['Helper', 'Support'] }), ours(deepwiki, { reviewed: false })])
    renderApp('/admin/tools')
    const rows = within(await screen.findByRole('list', { name: 'Tools' })).getAllByRole('listitem')
    expect(rows[0]).toHaveTextContent('Needs a key · Used by Helper and Support')
    expect(rows[1]).toHaveTextContent('Needs no key · No bot uses it yet · Your own, at mcp.deepwiki.test')
  })

  it('adds one that comes with Ahoy', async () => {
    const { fetch } = serve([ours(github)], { 'POST /api/v1/admin/tools': json(ours(deepwiki), 201) })
    renderApp('/admin/tools')
    await userEvent.click(await screen.findByRole('button', { name: 'Add tools' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Add DeepWiki' }))
    expect(within(dialog).queryByRole('button', { name: 'Add GitHub' })).not.toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(bodies(fetch, 'POST')).toEqual([{ known: 'deepwiki' }])
  })

  it('adds one of theirs, after showing what it says', async () => {
    let good = false
    const { fetch } = serve([], {
      'POST /api/v1/admin/tools/read': () =>
        good ? json({ ...github, title: 'Warehouse', host: 'warehouse.example.com' }) : refused('its address must start with https://'),
      'POST /api/v1/admin/tools': json(ours(github), 201),
    })
    renderApp('/admin/tools')
    expect(await screen.findByText('There are none yet.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add tools' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Add…' }))
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Start from an example' }))
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('its address must start with https://')
    good = true
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    const dialog = await screen.findByRole('dialog', { name: 'Add Warehouse' })
    expect(dialog).toHaveTextContent('warehouse.example.com')
    expect(dialog).toHaveTextContent('Key, kept secret')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add to the server' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(bodies(fetch, 'POST').at(-1)).toEqual({ description: EXAMPLE })
  })

  it('removes one after saying who loses it', async () => {
    const { calls } = serve([ours(github, { bots: ['Helper'] })], { 'DELETE /api/v1/admin/tools/t-github': nothing })
    renderApp('/admin/tools')
    await userEvent.click(await screen.findByRole('button', { name: 'More about GitHub' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Remove…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Remove GitHub?' })
    expect(dialog).toHaveTextContent('Helper can no longer use it')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(calls).toContain('DELETE /api/v1/admin/tools/t-github'))
  })

  it('keeps the app with which people sign in to one that asks for it', async () => {
    let app_id = ''
    const redirect = 'https://ahoy.test/auth/tools/callback'
    const { fetch } = serve([], {
      'GET /api/v1/admin/tools': () => items(ours({ ...github, sign_in: 'app' }, { app_id, redirect })),
      'PUT /api/v1/admin/tools/t-github/app': () => {
        app_id = 'Iv1'
        return nothing()
      },
    })
    renderApp('/admin/tools')
    expect(await screen.findByText(/Its sign-in is not set up/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More about GitHub' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Set up its sign-in…' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Sign-in of GitHub' }))
    expect(dialog.getByLabelText('Address to come back to')).toHaveValue(redirect)
    await userEvent.type(dialog.getByLabelText('Client ID'), ' Iv1 ')
    expect(dialog.getByRole('button', { name: 'Save' })).toBeDisabled()
    await userEvent.type(dialog.getByLabelText('Client secret'), 's3')
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.queryByText(/Its sign-in is not set up/)).not.toBeInTheDocument())
    expect(bodies(fetch, 'PUT')).toEqual([{ id: 'Iv1', secret: 's3' }])
  })
})

describe('the tools of a bot', () => {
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
    created_at: '2026-01-02T12:00:00Z',
    updated_at: '2026-01-02T12:00:00Z',
  } satisfies Workspace
  const has = (k: KnownTool, more: Partial<BotTool> = {}): BotTool => ({ ...k, id: `t-${k.id}`, reviewed: true, signs_in: k.sign_in === 'open', connected: true, signed_in: false, state: 'ok', tools: 3, mode: 'ask', exceptions: {}, actions: [], ...more })
  const free = (k: KnownTool, more: Partial<BotTool> = {}) => has(k, { connected: false, state: '', tools: 0, mode: '', ...more })
  const serve = (have: () => BotTool[], more: Parameters<typeof mockFetch>[0] = {}, permissions = OWNER) =>
    mockFetch({
      'GET /api/v1/me': json(makeMe({ permissions })),
      'GET /api/v1/workspaces/w-1': json(bot),
      'GET /api/v1/team/agents?limit=200&offset=0': list(),
      'GET /api/v1/workspaces/w-1/tools': () => items(...have()),
      ...more,
    })
  const section = async () => within(await screen.findByRole('region', { name: 'Tools' }))

  it('are given with a key', async () => {
    let connected = false
    const { fetch } = serve(() => [connected ? has(github, { state: '', asks: [{ ...key, chosen: true }] }) : free(github), free(deepwiki, { reviewed: false })], {
      'PUT /api/v1/workspaces/w-1/tools/t-github': () => {
        connected = true
        return json(has(github))
      },
    })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await (await section()).findByRole('button', { name: 'Add' }))
    expect(screen.getByRole('dialog')).toHaveTextContent('An administrator adds it in the settings of the server')
    await userEvent.click(screen.getByRole('button', { name: 'Add GitHub' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Connect GitHub to Helper' }))
    expect(dialog.getByRole('button', { name: 'Connect' })).toBeDisabled()
    expect(dialog.getByLabelText('Key')).toHaveAttribute('type', 'password')
    await userEvent.type(dialog.getByLabelText('Key'), 'ghp_1')
    await userEvent.click(dialog.getByRole('button', { name: 'Connect' }))
    expect(await screen.findByText('Not tried yet. Helper tries it as soon as it is running.')).toBeInTheDocument()
    expect(bodies(fetch, 'PUT')).toEqual([{ values: { authorization: 'ghp_1' }, mode: 'ask' }])
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  const goes = () => vi.stubGlobal('location', { ...window.location, assign: vi.fn() })

  it('are given with an account', async () => {
    serve(() => [free(notion)], { 'POST /api/v1/workspaces/w-1/tools/t-notion/sign-in': json({ url: 'https://notion.test/authorize' }) })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await (await section()).findByRole('button', { name: 'Add' }))
    expect(screen.getByRole('dialog')).toHaveTextContent('Needs an account')
    await userEvent.click(screen.getByRole('button', { name: 'Add Notion' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Connect Notion to Helper' }))
    expect(dialog.queryByRole('button', { name: 'Use a key instead' })).not.toBeInTheDocument()
    goes()
    await userEvent.click(dialog.getByRole('button', { name: 'Sign in to Notion' }))
    await waitFor(() => expect(window.location.assign).toHaveBeenCalledWith('https://notion.test/authorize'))
    expect(dialog.getByRole('button', { name: 'Sign in to Notion' })).toBeDisabled()
  })

  it('say where one signs in, and where that access goes, when nobody checked it', async () => {
    serve(() => [free({ ...notion, sign_in_at: 'login.other.test' }, { reviewed: false })])
    renderApp('/agents/w-1/settings')
    await userEvent.click(await (await section()).findByRole('button', { name: 'Add' }))
    await userEvent.click(screen.getByRole('button', { name: 'Add Notion' }))
    const dialog = await screen.findByRole('dialog', { name: 'Connect Notion to Helper' })
    expect(dialog).toHaveTextContent('You sign in at login.other.test, and Ahoy gives that access to mcp.notion.test.')
  })

  it('take a key where one may also sign in', async () => {
    const { fetch } = serve(() => [free({ ...github, sign_in: 'open' })], { 'PUT /api/v1/workspaces/w-1/tools/t-github': json(has(github)) })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await (await section()).findByRole('button', { name: 'Add' }))
    await userEvent.click(screen.getByRole('button', { name: 'Add GitHub' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Use a key instead' }))
    await userEvent.type(screen.getByLabelText('Key'), 'ghp_1')
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(bodies(fetch, 'PUT')).toEqual([{ values: { authorization: 'ghp_1' }, mode: 'ask' }]))
  })

  it('wait for an administrator where Ahoy has to be registered', async () => {
    serve(() => [free({ ...notion, sign_in: 'app' })])
    renderApp('/agents/w-1/settings')
    await userEvent.click(await (await section()).findByRole('button', { name: 'Add' }))
    await userEvent.click(screen.getByRole('button', { name: 'Add Notion' }))
    const dialog = await screen.findByRole('dialog', { name: 'Connect Notion to Helper' })
    expect(dialog).toHaveTextContent('an administrator has to set that up first')
    expect(within(dialog).queryByRole('button', { name: /Sign in|Connect/ })).not.toBeInTheDocument()
  })

  it('ask to sign in again when that has ended', async () => {
    serve(() => [has(notion, { signed_in: true, state: 'denied' })], { 'POST /api/v1/workspaces/w-1/tools/t-notion/sign-in': refused('Notion does not answer; try again in a while') })
    renderApp('/agents/w-1/settings')
    const tools = await section()
    expect(await tools.findByText(/The sign-in has ended/)).toBeInTheDocument()
    await userEvent.click(tools.getByRole('button', { name: 'Sign in again to Notion' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Access of Helper to Notion' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Sign in again' }))
    expect(await dialog.findByText('Notion does not answer; try again in a while')).toBeInTheDocument()
    expect(dialog.getByRole('button', { name: 'Sign in again' })).toBeEnabled()
  })

  it.each([
    ['denied', free(notion), 'You did not let Ahoy in to Notion. Helper is not connected to it.'],
    ['failed', has(notion, { signed_in: true }), 'The sign-in to Notion did not finish. Try it again. What it had stays as it was.'],
  ])('say when a sign-in was %s', async (how, tool, text) => {
    const scrolled = vi.fn()
    Element.prototype.scrollIntoView = scrolled // jsdom has none
    serve(() => [tool])
    renderApp(`/agents/w-1/settings?tool=t-notion&sign_in=${how}`)
    expect(await (await section()).findByRole('alert')).toHaveTextContent(text)
    expect(scrolled).toHaveBeenCalled()
  })

  it('say how it went, as soon as it is known', async () => {
    let now = [has(github, { asks: [{ ...key, chosen: true }] }), has(deepwiki, { state: 'unreachable' })]
    serve(() => now)
    renderApp('/agents/w-1/settings')
    const tools = await section()
    expect(await tools.findByText('Asks before changes · With a key · 3 tools')).toBeInTheDocument()
    expect(tools.getByText('It cannot be reached. Helper answers without it, and keeps trying.')).toBeInTheDocument()
    now = [has(github, { state: 'denied', asks: [{ ...key, chosen: true }] })]
    act(() => FakeEventSource.last.say('agents'))
    expect(await tools.findByText(/It does not accept the access you gave it/)).toBeInTheDocument()
    await userEvent.click(tools.getByRole('button', { name: 'Change the access of GitHub' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'Access of Helper to GitHub' }))
    expect(dialog.getByText(/Saved. It is not shown again./)).toBeInTheDocument()
    expect(dialog.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('are taken away after asking', async () => {
    const { calls } = serve(() => [has(github)], { 'DELETE /api/v1/workspaces/w-1/tools/t-github': nothing })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await (await section()).findByRole('button', { name: 'More about GitHub' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Remove…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Remove GitHub from Helper?' })
    expect(dialog).toHaveTextContent('the access you gave it is deleted from Ahoy')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(calls).toContain('DELETE /api/v1/workspaces/w-1/tools/t-github'))
  })

  const actions = [
    { name: 'list_issues', title: '', kind: 'read' as const },
    { name: 'create_issue', title: 'Create an issue', kind: 'change' as const },
    { name: 'delete_issue', title: '', kind: 'delete' as const },
  ]

  it('do what one says when they are given', async () => {
    const { fetch } = serve(() => [free(deepwiki)], { 'PUT /api/v1/workspaces/w-1/tools/t-deepwiki': json(has(deepwiki)) })
    renderApp('/agents/w-1/settings')
    await userEvent.click(await (await section()).findByRole('button', { name: 'Add' }))
    await userEvent.click(screen.getByRole('button', { name: 'Add DeepWiki' }))
    const choice = within(await screen.findByRole('group', { name: 'What can Helper do in DeepWiki?' }))
    expect(choice.getByRole('radio', { name: /^Ask me before changes/ })).toBeChecked()
    await userEvent.click(choice.getByRole('radio', { name: /^Only read/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(bodies(fetch, 'PUT')).toEqual([{ values: {}, mode: 'read' }]))
  })

  it('have exceptions to what they may do', async () => {
    const { fetch } = serve(() => [has(github, { actions, exceptions: { gone: 'never', list_issues: 'ask' } })], { 'PUT /api/v1/workspaces/w-1/tools/t-github/rules': json(has(github)) })
    renderApp('/agents/w-1/settings')
    const tools = await section()
    expect(await tools.findByText(/^Asks before changes, with 2 exceptions/)).toBeInTheDocument()
    await userEvent.click(tools.getByRole('button', { name: 'More about GitHub' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'What it may do…' }))
    const dialog = within(await screen.findByRole('dialog', { name: 'What Helper may do in GitHub' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Add an exception' }))
    await userEvent.click(dialog.getByRole('combobox', { name: 'Action' }))
    expect(screen.queryByRole('option', { name: /List issues/ })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('option', { name: /Create an issue/ }))
    expect(dialog.getByRole('combobox', { name: 'Create an issue' })).toHaveTextContent('On its own')
    await userEvent.click(dialog.getByRole('button', { name: 'More about Gone' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Remove the exception' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(bodies(fetch, 'PUT')).toEqual([{ exceptions: { gone: null, create_issue: 'free' } }]))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('say when the bot is too old to be given them', async () => {
    serve(() => [has(github, { state: 'outdated' })])
    renderApp('/agents/w-1/settings')
    expect(await (await section()).findByText(/cannot ask for permission, so it does not get it/)).toBeInTheDocument()
  })

  it('are not offered to an agent, which has those of its program', async () => {
    const { calls } = serve(() => [], { 'GET /api/v1/workspaces/w-1': json({ ...bot, bot: false }) })
    renderApp('/agents/w-1/settings')
    await screen.findByRole('region', { name: 'General' })
    expect(screen.queryByRole('region', { name: 'Tools' })).not.toBeInTheDocument()
    expect(calls).not.toContain('GET /api/v1/workspaces/w-1/tools')
  })
})
