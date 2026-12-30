import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Room, ServerConnector } from '@/lib/api'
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

const serve = (more: Parameters<typeof mockFetch>[0] = {}) =>
  mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions: ADMIN })),
    'GET /api/v1/admin/connectors?offset=0': list(whatsapp, hidden),
    'GET /api/v1/rooms?joined=true&limit=200&offset=0': list(sales, help, news),
    'GET /api/v1/recipes': json({ items: [] }),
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

  it('adds one that talks with people to a channel that the caller manages', async () => {
    const { fetch } = serve({ 'POST /api/v1/admin/connectors': json({ id: 'n-3', name: 'Shop', key: 'ahc_1' }, 201) })
    renderApp('/admin/connectors')
    await userEvent.click(await screen.findByRole('button', { name: 'Add a connector' }))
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
