import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Mascot, PictureInfo } from '@/lib/api'
import { anyMascot, CHARACTERS, COLORS, EXTRAS, EYES, knownMascot, mascotOf, moodOf } from '@/lib/mascots'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const at = '2026-01-02T12:00:00Z'
const desk = {
  id: 'w-1', owner_id: 'u-1', handle: 'desk', name: 'Desk', description: '', visibility: 'private', wake_policy: 'owner', bot: false, paused: false,
  review_answers: false, needs_approval: false, show_session: true, files: '', created_at: at, updated_at: at,
}

function serve(pictures: PictureInfo[] = []) {
  const state = { pictures, sent: undefined as Mascot | undefined }
  const list = (...items: unknown[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })
  const mock = mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions: ['ahoy:room:read', 'ahoy:team:read', 'ahoy:workspace:read', 'ahoy:workspace:write'] })),
    'GET /api/v1/workspaces/w-1': () => json(desk),
    'GET /api/v1/team/agents?limit=200&offset=0': () => list({ ...desk, mine: true, session: null }),
    'GET /api/v1/pictures': () => json({ items: state.pictures }),
    'PUT /api/v1/workspaces/w-1/mascot': () => {
      state.sent = JSON.parse(String(mock.fetch.mock.calls.at(-1)![1]!.body)) as Mascot
      state.pictures = [{ kind: 'agent', id: 'w-1', version: 'v2', mascot: state.sent }]
      return json(state.pictures[0])
    },
  })
  return state
}

const drawn = (inside: Element) => [...inside.querySelectorAll('[data-mascot]')].map((m) => m.getAttribute('data-mascot'))
const textOf = (m: Mascot) => `${m.character} ${m.color} ${m.eyes} ${m.extra}`

describe('a mascot', () => {
  it('is always the same for an agent, and they are not all alike', () => {
    expect(mascotOf('w-1')).toEqual(mascotOf('w-1'))
    const many = Array.from({ length: 600 }, (_, i) => mascotOf(`6f1c${i}-aa${i * 7}`))
    for (const [part, all] of [['character', CHARACTERS], ['color', COLORS], ['eyes', EYES], ['extra', EXTRAS]] as const) {
      for (const name of Object.keys(all)) expect(many.filter((m) => m[part] === name).length, name).toBeGreaterThan(40)
    }
    expect(Object.keys(CHARACTERS)).toContain(anyMascot().character)
  })

  it('is drawn when it has a part that this version does not know', () => {
    const look = knownMascot({ character: 'toString', color: 'mint', eyes: 'nope', extra: 'nope' }, 'w-1')
    expect(look).toEqual({ character: mascotOf('w-1').character, color: 'mint', eyes: mascotOf('w-1').eyes, extra: 'none' })
  })

  it('does what its agent does', () => {
    expect([undefined, 'online', 'key', 'working', 'waiting', 'paused', 'offline'].map((p) => moodOf(p as never))).toEqual([
      'awake', 'awake', 'awake', 'working', 'waiting', 'asleep', 'asleep',
    ])
  })

  it('is what an agent without an image has, and its owner makes another', async () => {
    const state = serve()
    renderApp('/agents/w-1/settings')
    await userEvent.click(await screen.findByRole('button', { name: 'Edit mascot' }))
    expect(drawn(document.body)).toContain(textOf(mascotOf('w-1')))
    const dialog = screen.getByRole('dialog', { name: 'Mascot of Desk' })
    const choose = (group: string, name: string) => userEvent.click(within(within(dialog).getByRole('group', { name: group })).getByRole('button', { name }))
    await choose('Character', 'Whale')
    await choose('Color', 'Pink')
    await choose('Eyes', 'Only one')
    await choose('Extra', 'Captain hat')
    await choose('See it', 'Working')
    expect(dialog.querySelector('.mascot')).toHaveAttribute('data-mood', 'working')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(state.sent).toEqual({ character: 'whale', color: 'pink', eyes: 'one', extra: 'captain' })
    expect(new Set(drawn(document.body))).toEqual(new Set(['whale pink one captain']))
  })

  it('gives its place to an image', async () => {
    serve([{ kind: 'agent', id: 'w-1', version: 'v1' }])
    renderApp('/agents/w-1/settings')
    expect(await screen.findByRole('button', { name: 'Use a mascot' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Remove: Image' })).toBeInTheDocument()
    expect(drawn(document.body)).toEqual([])
  })
})
