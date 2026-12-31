import 'fake-indexeddb/auto'
import { QueryClient } from '@tanstack/react-query'
import { waitFor } from '@testing-library/react'

import { makeMe } from '@/test/utils'

/** The app as it opens: what it knew in memory is gone. */
async function open() {
  vi.resetModules()
  const seen = await import('@/lib/seen')
  await seen.startSeen()
  const client = new QueryClient()
  seen.keepQueries(client)
  // The same class that the fresh modules compare with.
  const { ApiError } = await import('@/lib/api')
  return { ...seen, client, ApiError }
}

const touch = (coarse: boolean) => vi.stubGlobal('matchMedia', () => ({ matches: coarse, addEventListener: () => {}, removeEventListener: () => {} }))

const hide = () => {
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
  document.dispatchEvent(new Event('visibilitychange'))
}

async function visit() {
  const app = await open()
  app.client.setQueryData(['me'], makeMe())
  app.client.setQueryData(['push'], { public_key: 'k' })
  hide()
  await waitFor(async () => expect((await open()).client.getQueryData(['me'])).toBeDefined())
}

describe('what a phone keeps', () => {
  beforeEach(() => {
    touch(true)
    window.history.replaceState(null, '', '/s/acme/chats')
  })
  afterEach(async () => {
    await (await open()).eraseSeen()
    window.history.replaceState(null, '', '/')
  })

  it('is there when it opens again, to be asked for again, and only what the first screens need', async () => {
    await visit()
    const { client } = await open()
    expect(client.getQueryData(['me'])).toEqual(makeMe())
    expect(client.getQueryState(['me'])?.isInvalidated).toBe(true)
    expect(client.getQueryData(['push'])).toBeUndefined()
  })

  it('opens in the last server', async () => {
    await visit()
    localStorage.setItem('ahoy.server', 'acme')
    window.history.replaceState(null, '', '/')
    await open()
    expect(window.location.pathname).toBe('/s/acme')
  })

  it('is of one server', async () => {
    await visit()
    window.history.replaceState(null, '', '/s/other/chats')
    expect((await open()).client.getQueryData(['me'])).toBeUndefined()
  })

  it('goes when one signs out, and what is learnt later is not kept', async () => {
    await visit()
    const app = await open()
    expect(await app.eraseSeen()).toBe(true)
    app.client.setQueryData(['me'], makeMe())
    hide()
    expect((await open()).client.getQueryData(['me'])).toBeUndefined()
  })

  it('says when it is of someone else', async () => {
    await visit()
    const app = await open()
    expect(app.isOfAnother('u-1')).toBe(false)
    expect(app.isOfAnother('u-2')).toBe(true)
  })

  it('goes when nobody knows whose it is, so the next person does not find it', async () => {
    await visit()
    const app = await open()
    app.client.setQueryData(['people', 'me'], { name: 'Ann' })
    hide()
    await waitFor(async () => expect((await open()).client.getQueryData(['people', 'me'])).toBeDefined())
    await app.client.fetchQuery({ queryKey: ['me'], queryFn: () => Promise.reject(new app.ApiError(403, 'FORBIDDEN', 'no')), retry: false }).catch(() => {})
    hide()
    await waitFor(async () => expect((await open()).client.getQueryData(['me'])).toBeUndefined())
    hide()
    const next = await open()
    next.client.setQueryData(['me'], makeMe())
    hide()
    await waitFor(async () => expect((await open()).client.getQueryData(['me'])).toBeDefined())
    expect((await open()).client.getQueryData(['people', 'me'])).toBeUndefined()
  })

  it('is nothing on a computer', async () => {
    touch(false)
    const app = await open()
    app.client.setQueryData(['me'], makeMe())
    hide()
    touch(true)
    expect((await open()).client.getQueryData(['me'])).toBeUndefined()
  })
})
