import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { Person, PictureInfo, Profile } from '@/lib/api'
import { timeIn, whereabouts } from '@/lib/people'
import { FakeEventSource } from '@/test/eventSource'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const ann: Person = {
  id: 'u-1',
  handle: 'ann',
  name: 'Ann',
  email: 'ann@acme.test',
  title: 'CFO',
  status: 'Closing the year',
  location: 'Lima',
  timezone: 'America/Lima',
  about: '',
  last_seen_at: '2026-01-02T12:00:00Z',
}
const bob: Person = { ...ann, id: 'u-2', handle: 'bob', name: 'Bob', title: 'Sales', status: 'At a client' }

function serve(permissions = ['ahoy:room:read']) {
  const state = { me: ann, pictures: [] as PictureInfo[] }
  const list = (items: unknown[]) => json({ items, page: { total: items.length, limit: 200, offset: 0 } })
  const mock = mockFetch({
    'GET /api/v1/me': json(makeMe({ permissions })),
    'GET /api/v1/people/me': () => json(state.me),
    'GET /api/v1/people?limit=200&offset=0': () => list([state.me, bob]),
    'GET /api/v1/team/agents?limit=200&offset=0': () => list([]),
    'GET /api/v1/pictures': () => json({ items: state.pictures }),
    'PUT /api/v1/people/me/profile': () => {
      const sent = JSON.parse(String(mock.fetch.mock.calls.at(-1)![1]!.body)) as Profile
      state.me = { ...state.me, ...sent }
      return json(state.me)
    },
    'PUT /api/v1/people/me/picture': () => {
      state.pictures = [{ kind: 'person', id: 'u-1', version: 'v1' }]
      return json(state.pictures[0])
    },
    'DELETE /api/v1/people/me/picture': () => {
      state.pictures = []
      return new Response(null, { status: 204 })
    },
  })
  return { ...mock, state }
}

/** jsdom draws nothing. */
function fakeCanvas() {
  const close = vi.fn()
  vi.stubGlobal('createImageBitmap', vi.fn(async () => ({ width: 800, height: 400, close })))
  const drawImage = vi.fn()
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage } as never)
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((done) => done(new Blob(['small'], { type: 'image/png' })))
  return drawImage
}

const images = () => [...document.querySelectorAll('img')].map((i) => i.getAttribute('src'))

describe('own profile', () => {
  it('saves what changed and shows the new name everywhere', async () => {
    const { state } = serve()
    renderApp('/me')
    const form = await screen.findByRole('form', { name: 'Profile' })
    expect(within(form).getByRole('button', { name: 'Save profile' })).toBeDisabled()
    const name = within(form).getByRole('textbox', { name: 'Name' })
    await userEvent.clear(name)
    await userEvent.type(name, 'Annie')
    await userEvent.selectOptions(within(form).getByRole('combobox', { name: 'Time zone' }), 'Europe/Madrid')
    await userEvent.click(within(form).getByRole('button', { name: 'Save profile' }))

    expect(await screen.findByText('Saved.')).toBeInTheDocument()
    expect(state.me).toMatchObject({ name: 'Annie', title: 'CFO', timezone: 'Europe/Madrid' })
    expect(within(screen.getByRole('complementary')).getByText('Annie')).toBeInTheDocument()
  })

  it('sends a small square of the chosen image, shows it and takes it away', async () => {
    const drawImage = fakeCanvas()
    const { fetch } = serve()
    renderApp('/me')
    fireEvent.change(await screen.findByLabelText('Your picture: file'), {
      target: { files: [new File(['a big photo'], 'me.jpg', { type: 'image/jpeg' })] },
    })
    await waitFor(() => expect(images()).toContain('/api/v1/pictures/person/u-1?v=v1'))
    expect(drawImage).toHaveBeenCalledWith(expect.anything(), 200, 0, 400, 400, 0, 0, 384, 384)
    const sent = fetch.mock.calls.find(([, init]) => init?.method === 'PUT')![1]!
    expect(sent.body).toBeInstanceOf(Blob)
    expect(sent.headers).toMatchObject({ 'Content-Type': 'image/png' })

    await userEvent.click(screen.getByRole('button', { name: 'Remove: Your picture' }))
    await waitFor(() => expect(images()).toEqual([]))
  })

  it('says when the file is not an image', async () => {
    vi.stubGlobal('createImageBitmap', vi.fn(async () => Promise.reject(new Error('nope'))))
    serve()
    renderApp('/me')
    fireEvent.change(await screen.findByLabelText('Your picture: file'), { target: { files: [new File(['x'], 'x.pdf')] } })
    expect(await screen.findByText(/not an image/)).toHaveAttribute('role', 'alert')
  })
})

describe('profiles of others', () => {
  it('shows title and status in the list, and what changes while it is open', async () => {
    const { state } = serve()
    renderApp('/team')
    const list = await screen.findByRole('list', { name: 'People' })
    expect(within(list).getByText('Sales')).toBeInTheDocument()
    expect(within(list).getByText('At a client')).toBeInTheDocument()

    state.pictures = [{ kind: 'person', id: 'u-2', version: 'v9' }]
    FakeEventSource.last.say('people')
    await waitFor(() => expect(images()).toEqual(['/api/v1/pictures/person/u-2?v=v9']))
    fireEvent.error(document.querySelector('img')!) // one that does not load leaves the initials
    expect(images()).toEqual([])
  })

  it('tells the time where they are', () => {
    const now = new Date('2026-01-02T17:00:00Z')
    expect(timeIn('America/Lima', now)).toMatch(/12:00/)
    expect(timeIn('Mars/Olympus', now)).toBeUndefined()
    expect(whereabouts({ location: 'Lima', timezone: '' }, now)).toBe('Lima')
    expect(whereabouts({ location: 'Lima', timezone: 'America/Lima' }, now)).toMatch(/^Lima · .*local time$/)
  })
})

describe('the logo of the server', () => {
  it('is changed by who administers it', async () => {
    serve(['ahoy:room:read', 'ahoy:admin:access'])
    renderApp('/admin')
    expect(await screen.findByRole('heading', { name: 'Logo of Acme' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Upload an image: Logo' })).toBeInTheDocument()
  })
})
