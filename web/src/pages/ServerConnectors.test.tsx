import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { BotRun, BotRunner, BotSetup, ListedBot, Room, ServerConnector } from '@/lib/api'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const ADMIN = ['ahoy:room:read', 'ahoy:room:write', 'ahoy:admin:access']
const list = <T,>(...items: T[]) => json({ items, page: { total: items.length, limit: 50, offset: 0 } })
const done = () => new Response(null, { status: 204 })

const channel = (id: string, slug: string, actions: Room['actions']) => ({ id, kind: 'room', slug, name: slug, role: 'admin', actions }) as Room
const sales = channel('r-1', 'sales', ['post', 'manage'])
const help = channel('r-2', 'help', ['post', 'manage'])
const news = channel('r-3', 'news', ['post'])

const whatsapp: ServerConnector = {
  id: 'n-1',
  name: 'WhatsApp',
  kind: 'app',
  hint: 'abcd',
  by: 'Ann',
  silent: false,
  waiting: 0,
  tools: [],
  agents: [],
  created_at: '2026-01-02T12:00:00Z',
  last_used_at: null,
  seen_at: null,
  pairing: { state: 'done', account: '+51 999' },
  room: { id: 'r-1', slug: 'sales', name: 'Sales', manages: true },
}
const hidden: ServerConnector = { ...whatsapp, id: 'n-2', name: 'Grafana', kind: 'hook', by: 'Bob', pairing: undefined, room: null }

const cellar: BotRunner = { id: 'm-1', name: 'Cellar', state: 'online', hint: 'ab12', memory_mb: 2048, cpus: 2, created_at: '2026-01-02T12:00:00Z' }
const bookings: ServerConnector = { ...whatsapp, id: 'n-3', name: 'Bookings', pairing: undefined }
const listed: ListedBot = { id: 'n-3', kind: 'connector', name: 'Bookings', owner_id: 'u-1', on: false, state: '', memory_mb: 256, runner_id: 'm-1' }
const setup: BotSetup = {
  while_working: 'steer',
  name: 'Bookings',
  about: 'Tables of the restaurant',
  settings: [{ id: 'key', name: 'Key', type: 'secret', default: '', value: '', chosen: false }],
  missing: [],
  conversations: { value: 1, max: 1, chosen: false },
  environments: { value: 1, max: 1, chosen: false },
  pages: [],
  updated_at: '2026-01-02T12:00:00Z',
}
const off: BotRun = { on: false, state: '', serving: false, up: 0, environments: 1, current: true, runner: 'online', missing: [] }
const zip = new File(['abcdef'], 'bookings.zip', { type: 'application/zip' })
const pack = (more: object) => json({ id: 'p-1', received: 6, ready: true, part_bytes: 10, ...more })

const serve = (more: Parameters<typeof mockFetch>[0] = {}) =>
  mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
    'GET /api/v1/admin/connectors?offset=0': list(whatsapp, hidden),
    'GET /api/v1/rooms?joined=true&limit=200&offset=0': list(sales, help, news),
    'GET /api/v1/recipes': json({ items: [{ id: 'github', name: 'GitHub', about: 'Pull requests and issues', setup: '', signed: 'ours', events: [] }] }),
    'GET /api/v1/catalog/connectors': json({
      items: [
        { id: 'whatsapp', name: 'WhatsApp', about: 'The conversations of a number.', example: false },
        { id: 'bookings', name: 'Bookings', about: 'Books tables', example: true },
      ],
    }),
    'GET /api/v1/bots/runs': json([]),
    'GET /api/v1/bots/runners': json([cellar]),
    ...more,
  })

const sent = (fetch: ReturnType<typeof mockFetch>['fetch'], method: string) =>
  fetch.mock.calls.filter(([, init]) => init?.method === method).map(([, init]) => JSON.parse(init!.body as string) as unknown)

async function choose(name: string, option: RegExp) {
  await userEvent.click(await screen.findByRole('combobox', { name }))
  await userEvent.click(await screen.findByRole('option', { name: option }))
}

describe('the connectors of the server', () => {
  it('lists them with their channel, and says nothing of a private one', async () => {
    serve()
    renderApp('/admin/connectors')
    const [first, second] = within(await screen.findByRole('list', { name: 'Connectors' })).getAllByRole('listitem')
    expect(within(first!).getByRole('link', { name: '#sales' })).toHaveAttribute('href', expect.stringMatching(/rooms\/r-1\/settings$/))
    expect(within(first!).getByText('Linked · +51 999')).toBeInTheDocument()
    expect(second).toHaveTextContent('Grafana in a private channel')
    await userEvent.click(within(second!).getByRole('button', { name: 'More about Grafana' }))
    expect(screen.getByRole('menuitem', { name: 'Remove…' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Move to another channel…' })).not.toBeInTheDocument()
  })

  it('is only for administrators', async () => {
    const { calls } = serve({ 'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:room:read', 'ahoy:room:write'] })) })
    renderApp('/admin/connectors')
    await waitFor(() => expect(calls).toContain('GET /api/v1/me'))
    await screen.findByRole('main')
    expect(calls).not.toContain('GET /api/v1/admin/connectors?offset=0')
  })

  it('gives a key for a program that runs somewhere else, in a channel that the caller manages', async () => {
    const { fetch } = serve({ 'POST /api/v1/admin/connectors': json({ id: 'n-3', name: 'Shop', key: 'ahc_1' }, 201) })
    renderApp('/admin/connectors')
    await userEvent.click(await screen.findByRole('button', { name: 'Add a connector' }))
    await userEvent.click(screen.getByRole('button', { name: 'Get a key…' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Shop')
    expect(screen.getByRole('button', { name: 'Create key' })).toBeDisabled()
    await userEvent.click(await screen.findByRole('combobox', { name: 'Channel' }))
    expect(await screen.findByRole('option', { name: '#sales' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: '#news' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('option', { name: '#help' }))
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }))
    expect(await screen.findByRole('textbox', { name: 'Key' })).toHaveValue('ahc_1')
    expect(sent(fetch, 'POST')).toEqual([{ name: 'Shop', kind: 'app', room_id: 'r-2' }])
  })

  it('moves one to another channel, and removes it', async () => {
    const { fetch, calls } = serve({ 'PUT /api/v1/admin/connectors/n-1/room': done, 'DELETE /api/v1/admin/connectors/n-1': done })
    renderApp('/admin/connectors')
    await userEvent.click(await screen.findByRole('button', { name: 'More about WhatsApp' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Move to another channel…' }))
    expect(screen.getByRole('dialog')).toHaveTextContent('Its key stays, and so does its phone.')
    await choose('Channel', /#help/)
    await userEvent.click(screen.getByRole('button', { name: 'Move' }))
    await waitFor(() => expect(sent(fetch, 'PUT')).toEqual([{ room_id: 'r-2' }]))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    await userEvent.click(await screen.findByRole('button', { name: 'More about WhatsApp' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Remove…' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(calls).toContain('DELETE /api/v1/admin/connectors/n-1'))
  })

  it('changes the settings that the connector declares, and says when it took them', async () => {
    const setting = (s: object) => ({ default: '', value: '', chosen: false, ...s })
    const answer = (taken: boolean, only: object) =>
      json({
        taken,
        connected: true,
        settings: [
          setting({ id: 'direct', name: 'Everyone', type: 'boolean', default: 'true', value: 'true' }),
          setting({ id: 'only', name: 'Numbers', type: 'list', ...only }),
          setting({ id: 'token', name: 'Token', type: 'secret', required: true, missing: true }),
          setting({ id: 'greeting', name: 'Greeting', type: 'text', when: { id: 'direct', is: 'false' } }),
        ],
      })
    let saved = false
    const { fetch } = serve({
      'GET /api/v1/admin/connectors?offset=0': list({ ...whatsapp, settings: 'attention' }, hidden),
      'GET /api/v1/admin/connectors/n-1/settings': () => (saved ? answer(true, { value: '+51 1', chosen: true }) : answer(true, { value: 'Ana', chosen: true, problem: 'It is not a number.' })),
      'PATCH /api/v1/admin/connectors/n-1/settings': () => {
        saved = true
        return answer(false, { value: '+51 1', chosen: true })
      },
    })
    renderApp('/admin/connectors')
    expect(await screen.findByText(/Its settings are missing something/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Settings of WhatsApp' }))
    const dialog = screen.getByRole('dialog', { name: 'Settings of WhatsApp' })
    expect(await within(dialog).findByText('It is not a number.')).toBeInTheDocument()
    expect(within(dialog).getByText('The connector needs this to work.')).toBeInTheDocument()
    const save = within(dialog).getByRole('button', { name: 'Save' })
    expect(save).toBeDisabled()
    expect(within(dialog).getByText('Everything it brings appears in #sales, where everyone in the channel can read it.')).toBeInTheDocument()
    expect(within(dialog).queryByLabelText('Greeting')).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('switch', { name: 'Everyone' }))
    expect(within(dialog).getByLabelText('Greeting')).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add another: Numbers' }))
    await userEvent.keyboard('+51 1{Enter}+51 2')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove Ana' }))
    expect(within(dialog).getByRole('textbox', { name: 'Numbers' })).toHaveValue('+51 1')
    expect(within(dialog).getByRole('textbox', { name: 'Numbers 2' })).toHaveValue('+51 2')
    await userEvent.click(within(dialog).getByRole('textbox', { name: 'Numbers 2' }))
    await userEvent.paste('+51 3\n+51 4\n')
    await userEvent.type(within(dialog).getByLabelText('Token'), 's3cret')
    await userEvent.click(save)
    expect(await within(dialog).findByText(/Waiting for the connector to take them/)).toBeInTheDocument()
    expect(sent(fetch, 'PATCH')).toEqual([{ values: { direct: 'false', only: '+51 1\n+51 2\n+51 3\n+51 4', token: 's3cret' } }])
    expect(await within(dialog).findByText('The connector is using these settings.', {}, { timeout: 4000 })).toBeInTheDocument()
  }, 15_000)

  it('links a phone with the code that the connector gives', async () => {
    const answers = [
      { state: 'needed', connected: false },
      { state: 'code', code: '2@abc', how: 'In the phone: Linked devices', connected: true },
      { state: 'done', account: '+51 999', connected: true },
    ]
    let linked = false
    serve({
      'GET /api/v1/admin/connectors?offset=0': () => list(linked ? whatsapp : { ...whatsapp, pairing: { state: 'needed', problem: 'The phone closed the session.' } }),
      'POST /api/v1/admin/connectors/n-1/pairing': () => {
        const next = answers.shift()
        linked = next?.state === 'done'
        return json(next)
      },
    })
    renderApp('/admin/connectors')
    expect(await screen.findByText('Not linked: The phone closed the session.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Link a phone to WhatsApp' }))
    const dialog = screen.getByRole('dialog', { name: 'Link a phone to WhatsApp' })
    expect(await within(dialog).findByText(/The connector is not running/)).toBeInTheDocument()
    expect(await within(dialog).findByTitle('Code to scan with the phone', {}, { timeout: 4000 })).toBeInTheDocument()
    expect(within(dialog).getByText('In the phone: Linked devices')).toBeInTheDocument()
    expect(await within(dialog).findByText('Linked · +51 999', {}, { timeout: 4000 })).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }))
    expect(await screen.findByText('Linked · +51 999')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Link a phone to WhatsApp' })).not.toBeInTheDocument()
  }, 15_000)
})

describe('a connector with code', () => {
  const page = {
    'GET /api/v1/admin/connectors?limit=200&offset=0': list(bookings),
    'GET /api/v1/admin/connectors/n-3/setup': json(setup),
    'GET /api/v1/admin/connectors/n-3/run': json(off),
    'GET /api/v1/bots/runs': json([listed]),
  }
  const start = async () => {
    renderApp('/admin/connectors')
    await userEvent.click(await screen.findByRole('button', { name: 'Add a connector' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Upload…' }))
    await userEvent.upload(await screen.findByLabelText('Choose a zip: file'), zip)
  }

  it('is taken from the catalog, without a zip or a key', async () => {
    const { calls, fetch } = serve({
      ...page,
      'POST /api/v1/admin/connectors': json({ id: 'n-3', name: 'Bookings', key: 'ahc_1' }, 201),
      'POST /api/v1/catalog/connectors/bookings/package': pack({ kind: 'connector', name: 'Bookings' }),
      'PUT /api/v1/admin/connectors/n-3/package': json(setup),
    })
    renderApp('/admin/connectors')
    await userEvent.click(await screen.findByRole('button', { name: 'Add a connector' }))
    const ready = await screen.findByRole('list', { name: 'Ready to use' })
    await within(ready).findByText('WhatsApp')
    await within(ready).findByText('GitHub')
    expect(within(ready).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['Add WhatsApp', 'Add GitHub', 'Add Bookings'])
    expect(within(ready).getByRole('link', { name: 'Download Bookings' })).toHaveAttribute('href', expect.stringMatching(/\/catalog\/connectors\/bookings\/content$/))
    expect(within(ready).queryByRole('link', { name: 'Download GitHub' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'How to write one' })).toHaveAttribute('href', expect.stringMatching(/\/docs\/integrations\/connectors\.md$/))

    await userEvent.click(within(ready).getByRole('button', { name: 'Add WhatsApp' }))
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('WhatsApp')
    await userEvent.click(screen.getByRole('button', { name: 'Back' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Add Bookings' }))
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('Bookings')
    await choose('Channel', /#help/)
    await userEvent.click(within(screen.getByRole('dialog', { name: 'Add Bookings' })).getByRole('button', { name: 'Add' }))
    expect(await screen.findByRole('form', { name: 'Configuration' })).toBeInTheDocument()
    expect(calls).toContain('POST /api/v1/catalog/connectors/bookings/package')
    expect(sent(fetch, 'PUT')).toEqual([{ package_id: 'p-1' }])
  }, 15_000)

  it('is added from its zip, and never shows a key', async () => {
    let failed = false
    const { calls, fetch } = serve({
      ...page,
      'POST /api/v1/bots/packages': pack({ kind: 'connector', name: 'Bookings', about: 'Tables of the restaurant' }),
      'POST /api/v1/admin/connectors': json({ id: 'n-3', name: 'Bookings', key: 'ahc_1' }, 201),
      'PUT /api/v1/admin/connectors/n-3/package': () => {
        if (failed) return json(setup)
        failed = true
        return json({ error: { code: 'INTERNAL', message: 'try later' } }, 500)
      },
    })
    await start()
    const dialog = screen.getByRole('dialog', { name: 'Upload a connector' })
    expect(await within(dialog).findByRole('textbox', { name: 'Name' })).toHaveValue('Bookings')
    const add = within(dialog).getByRole('button', { name: 'Add' })
    expect(add).toBeDisabled()
    await choose('Channel', /#help/)
    await userEvent.click(add)
    expect(await within(dialog).findByRole('alert')).toBeInTheDocument()
    expect(within(dialog).getByRole('textbox', { name: 'Name' })).toBeDisabled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add' }))
    expect(await screen.findByRole('form', { name: 'Configuration' })).toBeInTheDocument()
    expect(calls.filter((c) => c === 'POST /api/v1/admin/connectors')).toHaveLength(1)
    expect(sent(fetch, 'POST')).toContainEqual({ name: 'Bookings', kind: 'app', room_id: 'r-2' })
    expect(screen.queryByText(/ahc_1/)).not.toBeInTheDocument()
  }, 15_000)

  it('is not installed again when only its machine failed', async () => {
    let failed = false
    const { calls } = serve({
      ...page,
      'GET /api/v1/bots/runners': json([cellar, { ...cellar, id: 'm-2', name: 'Attic' }]),
      'POST /api/v1/bots/packages': pack({ kind: 'connector', name: 'Bookings' }),
      'POST /api/v1/admin/connectors': json({ id: 'n-3', name: 'Bookings', key: 'ahc_1' }, 201),
      'PUT /api/v1/admin/connectors/n-3/package': json(setup),
      'PUT /api/v1/bots/runs/n-3/runner': () => {
        if (failed) return done()
        failed = true
        return json({ error: { code: 'NOT_FOUND', message: 'machine not found' } }, 404)
      },
    })
    await start()
    await choose('Channel', /#help/)
    await choose('Machine', /Attic/)
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(await screen.findByText('machine not found')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(await screen.findByRole('form', { name: 'Configuration' })).toBeInTheDocument()
    expect(calls.filter((c) => c === 'PUT /api/v1/admin/connectors/n-3/package')).toHaveLength(1)
  }, 15_000)

  it('is not made from the zip of a bot', async () => {
    serve({ 'POST /api/v1/bots/packages': pack({ kind: 'bot', name: 'Browser' }) })
    await start()
    expect(await screen.findByText(/This zip is of a bot/)).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Name' })).not.toBeInTheDocument()
  })

  it('is configured and turned on in a page of its own', async () => {
    const { fetch } = serve({
      ...page,
      'PATCH /api/v1/admin/connectors/n-3/setup': json({ ...setup, settings: [{ ...setup.settings[0], chosen: true }] }),
      'POST /api/v1/admin/connectors/n-3/run': json({ ...off, on: true, state: 'running', serving: true, up: 1 }),
    })
    renderApp('/admin/connectors/n-3')
    const form = await screen.findByRole('form', { name: 'Configuration' })
    expect(await screen.findByText('Runs on Cellar')).toBeInTheDocument()
    expect(within(form).queryByLabelText('Environments')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'See connector.yaml' })).toBeInTheDocument()
    await userEvent.type(within(form).getByLabelText('Key'), 's3cret')
    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(sent(fetch, 'PATCH')).toEqual([{ values: { key: 's3cret' } }]))
    await userEvent.click(await screen.findByRole('switch', { name: 'On' }))
    expect(await screen.findByText('It is running, but it is not connected to Ahoy yet.')).toBeInTheDocument()
    expect(sent(fetch, 'POST')).toEqual([{ action: 'on' }])
  })

  it('says in the list how it is and where it runs, and what removing it deletes', async () => {
    serve({
      'GET /api/v1/admin/connectors?offset=0': list(bookings, whatsapp, hidden),
      'GET /api/v1/bots/runs': json([{ ...listed, on: true, state: 'failed' }]),
    })
    renderApp('/admin/connectors')
    expect(await screen.findByText('It does not work · Runs on Cellar')).toBeInTheDocument()
    // WhatsApp runs somewhere else. Grafana only calls an address, so it runs nowhere.
    expect(screen.getAllByText('Runs outside Ahoy')).toHaveLength(1)
    await userEvent.click(screen.getByRole('button', { name: 'More about WhatsApp' }))
    expect(screen.getByRole('menuitem', { name: 'Run it here' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    await userEvent.click(screen.getByRole('button', { name: 'More about Bookings' }))
    expect(screen.getByRole('menuitem', { name: 'Its code' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('menuitem', { name: 'Remove…' }))
    expect(screen.getByRole('dialog')).toHaveTextContent('Its code, its settings and everything it saved are deleted.')
  })
})
